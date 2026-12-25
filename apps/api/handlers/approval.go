package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
)

// Sentinels for RemindApprovalRequest's transaction: the tx body must signal a
// refusal by returning an error (to roll back), and the caller maps it to a code.
var (
	errApprovalNotFound = errors.New("approval: not found")
	errApprovalDecided  = errors.New("approval: already decided")
	errApprovalTooSoon  = errors.New("approval: reminder cooldown not elapsed")
	// errApprovalNoAdminIdentity guards the audit trail — see approveOneRequest.
	errApprovalNoAdminIdentity = errors.New("approval: admin identity required")
)

// ApprovalHandler manages admin approval workflows
type ApprovalHandler struct{}

func NewApprovalHandler() *ApprovalHandler {
	return &ApprovalHandler{}
}

// submittedDataValue returns the stored onboarding/menu payload as a parsed
// JSON object so the admin UI can render its fields. The column holds raw JSON
// text; returning it as a Go string made it marshal as an escaped string that
// the UI iterated character-by-character. Falls back to the raw string if it
// isn't valid JSON, and to nil when empty.
func submittedDataValue(raw string) interface{} {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var v interface{}
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return raw
	}
	return v
}

// GetApprovalRequests returns paginated approval requests with filters
// GET /admin/approvals?page=1&limit=20&type=&status=&chefId=&priority=&search=
func (h *ApprovalHandler) GetApprovalRequests(c *gin.Context) {
	db := database.DB
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	filterType := c.Query("type")
	filterStatus := c.Query("status")
	chefID := c.Query("chefId")
	priority := c.Query("priority")
	search := c.Query("search")

	if page < 1 {
		page = 1
	}
	if limit > 100 {
		limit = 100
	}
	offset := (page - 1) * limit

	query := db.Model(&models.ApprovalRequest{}).Preload("Chef.User").Preload("Partner.User").Preload("SubmittedBy")

	// Category filter: "chef" for chef/vendor requests, "driver" for driver requests
	category := c.Query("category")
	if category == "chef" {
		query = query.Where("type IN ?", []string{
			string(models.ApprovalKitchenOnboarding),
			string(models.ApprovalDocumentVerification),
			string(models.ApprovalMenuItemNew),
			string(models.ApprovalMenuItemUpdate),
			string(models.ApprovalPricingChange),
			string(models.ApprovalKitchenUpdate),
		})
	} else if category == "driver" {
		query = query.Where("type IN ?", []string{
			string(models.ApprovalDriverOnboarding),
			string(models.ApprovalDriverDocument),
		})
	}

	if filterType != "" {
		query = query.Where("type = ?", filterType)
	}
	if filterStatus != "" {
		query = query.Where("status = ?", filterStatus)
	}
	if chefID != "" {
		query = query.Where("chef_id = ?", chefID)
	}
	if priority != "" {
		query = query.Where("priority = ?", priority)
	}
	if search != "" {
		query = query.Where("title ILIKE ? OR description ILIKE ?", "%"+search+"%", "%"+search+"%")
	}
	// #697 — ?escalated=true powers the admin escalation panel: requests the
	// submitter has bumped ReminderEscalationThreshold+ times. escalated_at is
	// stamped once and never cleared, so this is "was escalated", which is what a
	// triage queue wants — an escalation does not stop mattering because someone
	// finally looked at it. Pair with ?status=pending for the live backlog.
	if c.Query("escalated") == "true" {
		query = query.Where("escalated_at IS NOT NULL")
	}
	if c.Query("reminded") == "true" {
		query = query.Where("reminder_count > 0")
	}

	var total int64
	query.Count(&total)

	var approvals []models.ApprovalRequest
	// #697: reminded requests float to the TOP, above priority.
	//
	// A bump is a chef saying "this has been sitting for a day and it is blocking
	// me". If it sorted below priority it would change nothing about what an admin
	// sees first, and the button would be theatre. Escalated (3+ bumps) outranks
	// merely-reminded; within each band, the most-reminded first, then oldest —
	// the one that has been ignored longest, not the one that just arrived.
	//
	// Everything untouched keeps the previous ordering exactly: priority, then
	// created_at DESC.
	query.Order(`
		CASE WHEN escalated_at IS NOT NULL THEN 0
		     WHEN reminder_count > 0 THEN 1
		     ELSE 2 END ASC,
		reminder_count DESC,
		CASE priority
			WHEN 'urgent' THEN 1
			WHEN 'high' THEN 2
			WHEN 'normal' THEN 3
			WHEN 'low' THEN 4
			ELSE 5
		END ASC,
		CASE WHEN reminder_count > 0 THEN created_at END ASC,
		created_at DESC
	`).Offset(offset).Limit(limit).Find(&approvals)

	// Surface who submitted each request + which kitchen, for every type.
	now := time.Now()
	for i := range approvals {
		approvals[i].PopulateDisplayFields()
		// Admins see the same reminder state the chef does — how many times this
		// has been chased is triage information.
		approvals[i].PopulateReminderFields(now)
	}

	c.JSON(http.StatusOK, gin.H{
		"data": approvals,
		"pagination": gin.H{
			"page":       page,
			"limit":      limit,
			"total":      total,
			"totalPages": (total + int64(limit) - 1) / int64(limit),
			"hasNext":    int64(offset+limit) < total,
			"hasPrev":    page > 1,
		},
	})
}

// GetApprovalCounts returns counts by status and by type
// GET /admin/approvals/counts
func (h *ApprovalHandler) GetApprovalCounts(c *gin.Context) {
	db := database.DB

	// Counts by status
	type StatusCount struct {
		Status string
		Count  int
	}
	var statusCounts []StatusCount
	db.Model(&models.ApprovalRequest{}).Select("status, count(*) as count").Group("status").Scan(&statusCounts)

	byStatus := make(map[string]int)
	totalCount := 0
	for _, sc := range statusCounts {
		byStatus[sc.Status] = sc.Count
		totalCount += sc.Count
	}

	// Counts by type (only pending)
	type TypeCount struct {
		Type  string
		Count int
	}
	var typeCounts []TypeCount
	db.Model(&models.ApprovalRequest{}).Where("status = ?", models.ApprovalPending).
		Select("type, count(*) as count").Group("type").Scan(&typeCounts)

	byType := make(map[string]int)
	for _, tc := range typeCounts {
		byType[tc.Type] = tc.Count
	}

	c.JSON(http.StatusOK, gin.H{
		"byStatus": byStatus,
		"byType":   byType,
		"total":    totalCount,
	})
}

// GetApprovalRequest returns a single approval request with all relations
// GET /admin/approvals/:id
func (h *ApprovalHandler) GetApprovalRequest(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid approval ID"})
		return
	}

	var approval models.ApprovalRequest
	if err := database.DB.
		Preload("Chef.User").
		Preload("Partner.User").
		Preload("SubmittedBy").
		Preload("ReviewedBy").
		First(&approval, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Approval request not found"})
		return
	}

	approval.PopulateDisplayFields()

	// Fetch documents based on approval type
	response := gin.H{
		"id":            approval.ID,
		"type":          approval.Type,
		"status":        approval.Status,
		"priority":      approval.Priority,
		"chefId":        approval.ChefID,
		"partnerId":     approval.PartnerID,
		"submittedById": approval.SubmittedByID,
		"reviewedById":  approval.ReviewedByID,
		"entityType":    approval.EntityType,
		"entityId":      approval.EntityID,
		"title":         approval.Title,
		"description":   approval.Description,
		"submittedData": submittedDataValue(approval.SubmittedData),
		"adminNotes":    approval.AdminNotes,
		"reviewedAt":    approval.ReviewedAt,
		"createdAt":     approval.CreatedAt,
		"updatedAt":     approval.UpdatedAt,
		"chef":          approval.Chef,
		"partner":       approval.Partner,
		"submittedBy":   approval.SubmittedBy,
		"reviewedBy":    approval.ReviewedBy,
		// Computed identity for the admin UI — works for every approval type.
		"requestedByName":  approval.RequestedByName,
		"requestedByEmail": approval.RequestedByEmail,
		"kitchenName":      approval.KitchenName,
	}

	// Fetch appropriate documents based on approval type
	if approval.Type == models.ApprovalDriverOnboarding || approval.Type == models.ApprovalDriverDocument {
		// Fetch partner (driver) documents
		var partnerDocs []models.DeliveryPartnerDocument
		database.DB.Where("partner_id = ?", approval.PartnerID).Order("created_at DESC").Find(&partnerDocs)
		docResponses := make([]map[string]interface{}, len(partnerDocs))
		for i, d := range partnerDocs {
			docResponses[i] = map[string]interface{}{
				"id":              d.ID,
				"type":            d.Type,
				"fileName":        d.FileName,
				"contentType":     d.ContentType,
				"fileSize":        d.FileSize,
				"status":          d.Status,
				"rejectionReason": d.RejectionReason,
				"createdAt":       d.CreatedAt,
			}
		}
		response["documents"] = docResponses
	} else {
		// Fetch chef documents
		var docs []models.ChefDocument
		database.DB.Where("chef_id = ?", approval.ChefID).Order("created_at DESC").Find(&docs)
		response["documents"] = docs

		// Docs-deadline guardrail: which of the country's required documents are
		// still missing, so the admin UI can show the checklist and explain why
		// Approve is refused (approveOneRequest hard-blocks on the same set).
		if approval.Type == models.ApprovalKitchenOnboarding {
			response["requiredDocsMissing"] = services.MissingChefDocs(approval.Chef.PayoutCountry, docs)
		}

		// Home-chefs-only review aids. Surface (1) whether the FSSAI number looks
		// like a State/Central licence — a larger, likely-commercial operator —
		// and (2) whether the kitchen type is anything other than home, so the
		// admin scrutinises before approving. Both are non-blocking hints; the
		// hard gate lives in ApproveRequest.
		if approval.ChefID != nil {
			response["fssaiLooksCommercial"] = services.FSSAILooksCommercial(approval.Chef.FSSAILicenseNumber)
			response["kitchenTypeNonHome"] = !approval.Chef.IsHomeKitchen()
		}
	}

	c.JSON(http.StatusOK, response)
}

// errApprovalNotHomeKitchen is the home-chefs-only gate failure (reused errApprovalNotFound above),
// so the single- and bulk-approve endpoints can map a failed approve to the right status / result.
var errApprovalNotHomeKitchen = errors.New("this kitchen is not an individual home kitchen and cannot be approved; Fe3dr onboards home chefs only")

// approveOneRequest applies the full approve flow to a single request: status guard, home-kitchen
// gate, status + history write, type-specific side effects (menu → is_approved, docs → verified,
// driver verification, onboarding activation), and the approval.approved event. Shared by
// ApproveRequest and BulkApproveRequests so bulk approval behaves identically to single approval.
// Returns a sentinel or descriptive error the caller maps to an HTTP status / per-item result.
func approveOneRequest(id uuid.UUID, adminUserID uuid.UUID, notes, mode string) error {
	// An approval that cannot name its approver is not an approval. Every
	// caller checks this too; this is the shared choke point so a future one
	// cannot reintroduce the unattributed writes of #968.
	if adminUserID == uuid.Nil {
		return errApprovalNoAdminIdentity
	}
	var approval models.ApprovalRequest
	if err := database.DB.First(&approval, "id = ?", id).Error; err != nil {
		return errApprovalNotFound
	}
	if approval.Status != models.ApprovalPending && approval.Status != models.ApprovalInfoRequested {
		return fmt.Errorf("cannot approve request with status '%s'", approval.Status)
	}
	// Home-chefs-only gate (defense in depth) — never activate a non-home kitchen.
	if approval.Type == models.ApprovalKitchenOnboarding && approval.ChefID != nil {
		var k models.ChefProfile
		if err := database.DB.First(&k, "id = ?", *approval.ChefID).Error; err == nil && !k.IsHomeKitchen() {
			return errApprovalNotHomeKitchen
		}
		// Docs-deadline guardrail: documents are skippable at submission, so an
		// application can sit in this queue without them — but it must never be
		// APPROVED without them. Verification is the promise that an admin saw
		// the ID proof, address proof and FSSAI licence.
		if !services.ChefDocsComplete(database.DB, *approval.ChefID) {
			return fmt.Errorf("cannot approve: the chef has not uploaded all required documents (ID proof, address proof, FSSAI licence) yet")
		}
	}

	previousStatus := string(approval.Status)
	now := time.Now()

	// Persist the admin's live/test choice before activation reads it.
	mode = models.NormalizeMode(mode)
	database.DB.Model(&approval).Updates(map[string]interface{}{
		"status":         models.ApprovalApproved,
		"reviewed_by_id": adminUserID,
		"reviewed_at":    &now,
		"admin_notes":    notes,
		"approved_mode":  mode,
	})

	history := models.ApprovalRequestHistory{
		ApprovalID:  approval.ID,
		FromStatus:  previousStatus,
		ToStatus:    string(models.ApprovalApproved),
		ChangedByID: adminUserID,
		Notes:       notes,
	}
	database.DB.Create(&history)

	// Apply side effects based on type
	switch approval.Type {
	case models.ApprovalKitchenOnboarding:
		// Verify and activate the chef, and promote the user role.
		if err := services.ActivateChefOnboarding(database.DB, approval.ID, mode); err != nil {
			log.Printf("onboarding: inline activation failed for approval %s: %v", approval.ID, err)
		}

	case models.ApprovalDocumentVerification:
		// Capture FSSAI lock state before verifying, so we can detect a renewal
		// lifting the lockout and welcome the chef back online (#92).
		var docChef models.ChefProfile
		wasFSSAILocked := false
		if err := database.DB.First(&docChef, "id = ?", approval.ChefID).Error; err == nil {
			wasFSSAILocked = services.IsChefFSSAIExpired(&docChef)
		}
		database.DB.Model(&models.ChefDocument{}).
			Where("chef_id = ? AND status = ?", approval.ChefID, models.DocStatusPending).
			Update("status", models.DocStatusVerified)
		// IsChefFSSAIExpired re-queries the now-verified docs; locked -> unlocked
		// means this verification was the renewal that brought the chef back.
		if wasFSSAILocked && !services.IsChefFSSAIExpired(&docChef) {
			_ = services.SendFSSAIBackOnlinePush(docChef.UserID)
		}

	case models.ApprovalMenuItemNew, models.ApprovalMenuItemUpdate, models.ApprovalPricingChange:
		// Approve the menu item — makes it visible + orderable for customers.
		database.DB.Model(&models.MenuItem{}).
			Where("id = ?", approval.EntityID).
			Update("is_approved", true)

	case models.ApprovalDriverOnboarding:
		if approval.PartnerID != nil {
			database.DB.Model(&models.DeliveryPartner{}).Where("id = ?", *approval.PartnerID).Updates(map[string]interface{}{
				"verification_status": models.VerificationApproved,
				"is_verified":         true,
				"verified_at":         &now,
				"verified_by_id":      adminUserID,
			})
			// Approve all pending partner documents
			database.DB.Model(&models.DeliveryPartnerDocument{}).
				Where("partner_id = ? AND status = ?", *approval.PartnerID, "pending").
				Update("status", "verified")
		}

	case models.ApprovalDriverDocument:
		if approval.PartnerID != nil {
			database.DB.Model(&models.DeliveryPartnerDocument{}).
				Where("partner_id = ? AND status = ?", *approval.PartnerID, "pending").
				Update("status", "verified")
		}
	}

	// Publish NATS event — include partner_id for driver approvals
	eventData := map[string]interface{}{
		"approval_id": approval.ID.String(),
		"type":        string(approval.Type),
		"title":       approval.Title,
		"notes":       notes,
	}
	if approval.ChefID != nil {
		eventData["chef_id"] = approval.ChefID.String()
	}
	if approval.PartnerID != nil {
		eventData["partner_id"] = approval.PartnerID.String()
	}
	if err := services.EnqueueEvent(database.DB, services.SubjectApprovalApproved, "approval.approved", adminUserID, eventData); err != nil {
		log.Printf("failed to enqueue approval.approved event: %v", err)
	}
	return nil
}

// ApproveRequest approves an approval request and applies side effects
// PUT /admin/approvals/:id/approve
func (h *ApprovalHandler) ApproveRequest(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid approval ID"})
		return
	}
	var req struct {
		Notes string `json:"notes"`
		// Mode is "live" (default) or "test". Absent means live, so an older
		// admin build keeps minting real kitchens exactly as before.
		Mode string `json:"mode"`
	}
	c.ShouldBindJSON(&req)
	adminUserID, ok := middleware.GetUserID(c)
	if !ok || adminUserID == uuid.Nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "admin identity required"})
		return
	}

	if err := approveOneRequest(id, adminUserID, req.Notes, req.Mode); err != nil {
		switch {
		case errors.Is(err, errApprovalNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "Approval request not found"})
		case errors.Is(err, errApprovalNotHomeKitchen):
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Approval request approved"})
}

// bulkApproveFailure is one id that couldn't be approved in a bulk call, with why.
type bulkApproveFailure struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

// BulkApproveRequests approves many requests in one call — the admin's "Approve selected" on the
// approvals queue. Best-effort per item: each is approved independently via the SAME flow as single
// approve, and the response reports how many succeeded plus any per-id failures, so one bad row
// (already-approved, wrong kitchen type) never blocks the rest.
// POST /admin/approvals/bulk-approve   {ids: ["…"], notes?: "…"}
func (h *ApprovalHandler) BulkApproveRequests(c *gin.Context) {
	var req struct {
		IDs   []string `json:"ids" binding:"required"`
		Notes string   `json:"notes"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if len(req.IDs) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "No approval ids provided"})
		return
	}
	// Bound the batch so one call can't approve an unbounded set in a single request.
	if len(req.IDs) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Too many ids (max 200 per bulk approve)"})
		return
	}
	adminUserID, ok := middleware.GetUserID(c)
	if !ok || adminUserID == uuid.Nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "admin identity required"})
		return
	}

	approved := 0
	failures := make([]bulkApproveFailure, 0)
	for _, raw := range req.IDs {
		id, err := uuid.Parse(raw)
		if err != nil {
			failures = append(failures, bulkApproveFailure{ID: raw, Error: "invalid id"})
			continue
		}
		// Bulk approve always mints LIVE kitchens. A sandbox kitchen is a
		// deliberate, one-at-a-time decision — minting a batch of them by
		// accident would be both surprising and hard to unpick.
		if err := approveOneRequest(id, adminUserID, req.Notes, models.ChefModeLive); err != nil {
			failures = append(failures, bulkApproveFailure{ID: raw, Error: err.Error()})
			continue
		}
		approved++
	}

	c.JSON(http.StatusOK, gin.H{
		"approved": approved,
		"failed":   len(failures),
		"failures": failures,
	})
}

// RejectRequest rejects an approval request and applies side effects
// PUT /admin/approvals/:id/reject
func (h *ApprovalHandler) RejectRequest(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid approval ID"})
		return
	}

	var req struct {
		Notes string `json:"notes"`
	}
	c.ShouldBindJSON(&req)

	adminUserID, ok := middleware.GetUserID(c)
	if !ok || adminUserID == uuid.Nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "admin identity required"})
		return
	}

	var approval models.ApprovalRequest
	if err := database.DB.First(&approval, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Approval request not found"})
		return
	}

	if approval.Status != models.ApprovalPending && approval.Status != models.ApprovalInfoRequested {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Cannot reject request with status '%s'", approval.Status)})
		return
	}

	previousStatus := string(approval.Status)
	now := time.Now()

	// Update approval request
	database.DB.Model(&approval).Updates(map[string]interface{}{
		"status":         models.ApprovalRejected,
		"reviewed_by_id": adminUserID,
		"reviewed_at":    &now,
		"admin_notes":    req.Notes,
	})

	// Create history entry
	history := models.ApprovalRequestHistory{
		ApprovalID:  approval.ID,
		FromStatus:  previousStatus,
		ToStatus:    string(models.ApprovalRejected),
		ChangedByID: adminUserID,
		Notes:       req.Notes,
	}
	database.DB.Create(&history)

	// Apply side effects based on type
	switch approval.Type {
	case models.ApprovalKitchenOnboarding:
		database.DB.Model(&models.ChefProfile{}).Where("id = ?", approval.ChefID).Updates(map[string]interface{}{
			"is_active": false,
		})

	case models.ApprovalDocumentVerification:
		database.DB.Model(&models.ChefDocument{}).
			Where("chef_id = ? AND status = ?", approval.ChefID, models.DocStatusPending).
			Updates(map[string]interface{}{
				"status":           models.DocStatusRejected,
				"rejection_reason": req.Notes,
			})

	case models.ApprovalMenuItemNew, models.ApprovalMenuItemUpdate, models.ApprovalPricingChange:
		// Rejected menu items stay unapproved (not visible to customers)
		database.DB.Model(&models.MenuItem{}).
			Where("id = ?", approval.EntityID).
			Update("is_approved", false)

	case models.ApprovalDriverOnboarding:
		if approval.PartnerID != nil {
			database.DB.Model(&models.DeliveryPartner{}).Where("id = ?", *approval.PartnerID).Updates(map[string]interface{}{
				"verification_status": models.VerificationRejected,
				"rejection_reason":    req.Notes,
				"is_verified":         false,
			})
		}

	case models.ApprovalDriverDocument:
		if approval.PartnerID != nil {
			database.DB.Model(&models.DeliveryPartnerDocument{}).
				Where("partner_id = ? AND status = ?", *approval.PartnerID, "pending").
				Updates(map[string]interface{}{
					"status":           "rejected",
					"rejection_reason": req.Notes,
				})
		}
	}

	// Publish NATS event — include partner_id for driver approvals
	eventData := map[string]interface{}{
		"approval_id": approval.ID.String(),
		"type":        string(approval.Type),
		"title":       approval.Title,
		"notes":       req.Notes,
	}
	if approval.ChefID != nil {
		eventData["chef_id"] = approval.ChefID.String()
	}
	if approval.PartnerID != nil {
		eventData["partner_id"] = approval.PartnerID.String()
	}
	if err := services.EnqueueEvent(database.DB, services.SubjectApprovalRejected, "approval.rejected", adminUserID, eventData); err != nil {
		log.Printf("failed to enqueue approval.rejected event: %v", err)
	}

	c.JSON(http.StatusOK, gin.H{"message": "Approval request rejected"})
}

// RequestMoreInfo requests additional information from the chef
// PUT /admin/approvals/:id/request-info
func (h *ApprovalHandler) RequestMoreInfo(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid approval ID"})
		return
	}

	var req struct {
		Notes string `json:"notes" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Notes are required when requesting more info"})
		return
	}

	adminUserID, ok := middleware.GetUserID(c)
	if !ok || adminUserID == uuid.Nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "admin identity required"})
		return
	}

	var approval models.ApprovalRequest
	if err := database.DB.First(&approval, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Approval request not found"})
		return
	}

	if approval.Status != models.ApprovalPending {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("Cannot request info for request with status '%s'", approval.Status)})
		return
	}

	previousStatus := string(approval.Status)

	// Update approval request
	database.DB.Model(&approval).Updates(map[string]interface{}{
		"status":      models.ApprovalInfoRequested,
		"admin_notes": req.Notes,
	})

	// Create history entry
	history := models.ApprovalRequestHistory{
		ApprovalID:  approval.ID,
		FromStatus:  previousStatus,
		ToStatus:    string(models.ApprovalInfoRequested),
		ChangedByID: adminUserID,
		Notes:       req.Notes,
	}
	database.DB.Create(&history)

	// Publish NATS event
	if err := services.EnqueueEvent(database.DB, services.SubjectApprovalInfoRequested, "approval.info_requested", adminUserID, map[string]interface{}{
		"approval_id": approval.ID.String(),
		"type":        string(approval.Type),
		"chef_id":     approval.ChefID,
		"title":       approval.Title,
		"notes":       req.Notes,
	}); err != nil {
		log.Printf("failed to enqueue approval.info_requested event: %v", err)
	}

	// Email the chef in parallel with the NATS event so they see the
	// request even if they don't open the app today. Fire-and-forget —
	// the in-app card is the authoritative surface, email is the
	// nudge. Errors logged, not returned to the admin who issued the
	// request.
	if approval.ChefID != nil {
		go sendApprovalInfoRequestedEmail(*approval.ChefID, approval.Title, req.Notes)
	}

	c.JSON(http.StatusOK, gin.H{"message": "More information requested"})
}

// sendApprovalInfoRequestedEmail looks up the chef's user email and
// fires the email template. Wrapped in its own function so the
// info_requested handler stays focused on its core workflow.
func sendApprovalInfoRequestedEmail(chefID uuid.UUID, title, notes string) {
	var chef models.ChefProfile
	if err := database.DB.Preload("User").First(&chef, "id = ?", chefID).Error; err != nil {
		log.Printf("info_requested email skipped: chef %s lookup failed: %v", chefID, err)
		return
	}
	if chef.User.Email == "" {
		log.Printf("info_requested email skipped: chef %s has no email on file", chefID)
		return
	}
	displayName := chef.User.FirstName
	if displayName == "" {
		displayName = chef.BusinessName
	}
	if displayName == "" {
		displayName = "there"
	}
	if err := services.GetEmailService().SendApprovalInfoRequested(chef.User.Email, displayName, title, notes); err != nil {
		log.Printf("info_requested email send failed for chef %s: %v", chefID, err)
	}
}

// GetApprovalHistory returns all history entries for a request
// GET /admin/approvals/:id/history
func (h *ApprovalHandler) GetApprovalHistory(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid approval ID"})
		return
	}

	// Verify the approval request exists
	var approval models.ApprovalRequest
	if err := database.DB.First(&approval, "id = ?", id).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Approval request not found"})
		return
	}

	var history []models.ApprovalRequestHistory
	database.DB.Where("approval_id = ?", id).
		Preload("ChangedBy").
		Order("created_at ASC").
		Find(&history)

	c.JSON(http.StatusOK, gin.H{"data": history})
}

// GetDocumentDownload returns a download URL for a document associated with an approval
// GET /admin/approvals/:id/documents/:docId
func (h *ApprovalHandler) GetDocumentDownload(c *gin.Context) {
	approvalID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid approval ID"})
		return
	}

	docID, err := uuid.Parse(c.Param("docId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid document ID"})
		return
	}

	// Verify the approval exists and get its chef_id
	var approval models.ApprovalRequest
	if err := database.DB.First(&approval, "id = ?", approvalID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Approval not found"})
		return
	}

	// Find the document and verify it belongs to the same chef as the approval
	var doc models.ChefDocument
	if err := database.DB.First(&doc, "id = ?", docID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Document not found"})
		return
	}

	// Verify the document belongs to the chef associated with this approval
	if approval.ChefID == nil || doc.ChefID != *approval.ChefID {
		c.JSON(http.StatusForbidden, gin.H{"error": "Document does not belong to this approval"})
		return
	}

	// For public files, return the stored URL directly
	if !models.IsPrivateDoc(doc.Type) {
		c.JSON(http.StatusOK, gin.H{
			"url":         doc.FilePath,
			"fileName":    doc.FileName,
			"contentType": doc.ContentType,
		})
		return
	}

	// For private files, generate a signed URL
	c.Header("Cache-Control", "private, no-store")
	signedURL, err := services.PrivateDownload(c.Request.Context(), "chefs/"+doc.ChefID.String()+"/"+string(doc.Type), doc.FilePath)
	if err != nil {
		log.Printf("Failed to generate signed URL for document %s: %v", doc.ID, err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to generate download URL"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"url":         signedURL,
		"fileName":    doc.FileName,
		"contentType": doc.ContentType,
	})
}

// GetChefApprovalRequests returns approval requests for the authenticated chef's kitchen
// GET /chef/admin-requests — accessible to chefs (not admin-only)
func (h *ApprovalHandler) GetChefApprovalRequests(c *gin.Context) {
	userID, _ := middleware.KitchenUserID(c)

	// Find chef profile for this user
	var chef models.ChefProfile
	if err := database.DB.Where("user_id = ?", userID).First(&chef).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"data": []interface{}{}, "pagination": gin.H{
			"page": 1, "limit": 20, "total": 0, "totalPages": 0, "hasNext": false, "hasPrev": false,
		}})
		return
	}

	// Get all approval requests for this chef's kitchen
	var requests []models.ApprovalRequest
	database.DB.Where("chef_id = ?", chef.ID).
		Preload("ReviewedBy").
		Order("created_at DESC").
		Find(&requests)

	// #697: the app renders a live countdown on the Remind button, so the server
	// says when each request unlocks. Deriving it client-side would put the rule
	// in two places and hand the decision to the device's clock.
	now := time.Now()
	for i := range requests {
		requests[i].PopulateReminderFields(now)
	}

	c.JSON(http.StatusOK, gin.H{
		"data": requests,
		"pagination": gin.H{
			"page":       1,
			"limit":      100,
			"total":      len(requests),
			"totalPages": 1,
			"hasNext":    false,
			"hasPrev":    false,
		},
	})
}

// RespondToApprovalRequest allows a chef to respond to an admin request
// PUT /chef/admin-requests/:id/respond — accessible to chefs
func (h *ApprovalHandler) RespondToApprovalRequest(c *gin.Context) {
	userID, _ := middleware.KitchenUserID(c)
	actorID, _ := middleware.GetUserID(c)
	requestID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request ID"})
		return
	}

	var req struct {
		Response string `json:"response" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Response message is required"})
		return
	}

	// Verify the approval belongs to this chef
	var chef models.ChefProfile
	if err := database.DB.Where("user_id = ?", userID).First(&chef).Error; err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "No kitchen profile found"})
		return
	}

	var approval models.ApprovalRequest
	if err := database.DB.Where("id = ? AND chef_id = ?", requestID, chef.ID).First(&approval).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Request not found"})
		return
	}

	// Update status back to pending (chef has responded)
	oldStatus := string(approval.Status)
	database.DB.Model(&approval).Updates(map[string]interface{}{
		"status": models.ApprovalPending,
	})

	// Create history entry for the chef's response
	history := models.ApprovalRequestHistory{
		ApprovalID:  approval.ID,
		FromStatus:  oldStatus,
		ToStatus:    string(models.ApprovalPending),
		ChangedByID: actorID,
		Notes:       req.Response,
	}
	database.DB.Create(&history)

	// Publish NATS event to notify admins
	if err := services.EnqueueEvent(database.DB, services.SubjectApprovalCreated, "approval.chef_responded", userID, map[string]interface{}{
		"approval_id": approval.ID.String(),
		"type":        string(approval.Type),
		"chef_id":     chef.ID.String(),
		"title":       approval.Title,
		"response":    req.Response,
	}); err != nil {
		log.Printf("failed to enqueue approval.chef_responded event: %v", err)
	}

	// Create notification for all admin users
	var admins []models.User
	database.DB.Where("role = ?", models.RoleAdmin).Find(&admins)
	for _, admin := range admins {
		notif := &models.Notification{
			UserID:  admin.ID,
			Type:    "chef_responded",
			Title:   "Chef Responded: " + approval.Title,
			Message: req.Response,
		}
		database.DB.Create(notif)
	}

	services.LogAudit(c, "chef.approval.respond", "approval_request", approval.ID.String(),
		gin.H{"status": oldStatus}, gin.H{"type": string(approval.Type), "status": string(models.ApprovalPending)})

	c.JSON(http.StatusOK, gin.H{"message": "Response sent to admin"})
}

// RemindApprovalRequest lets the submitter bump a request the admin has not got
// to yet (#697).
//
// POST /chef/admin-requests/:id/remind
//
// Before this, a chef whose request sat unattended had exactly one lever:
// contact support. The bump is theirs to pull — on a cooldown so it stays a
// signal rather than a spam button, and escalating if it keeps being ignored.
//
// The cadence lives in models.ApprovalRequest (ReminderCooldownFor /
// NextReminderAt) so the rule is stated once and the clients render it rather
// than re-derive it.
func (h *ApprovalHandler) RemindApprovalRequest(c *gin.Context) {
	userID, _ := middleware.KitchenUserID(c)
	requestID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request ID"})
		return
	}

	var chef models.ChefProfile
	if err := database.DB.Where("user_id = ?", userID).First(&chef).Error; err != nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "No kitchen profile found"})
		return
	}

	now := time.Now()
	var approval models.ApprovalRequest
	var escalatedNow bool

	// One transaction under a row lock. The cooldown check and the increment MUST
	// be atomic: a double-tap (or two devices) would otherwise both read the same
	// pre-bump state, both pass the check, and both increment — burning two of the
	// three bumps that lead to escalation, and firing two admin pings. The lock is
	// a no-op on sqlite, where the tests are deterministic anyway.
	txErr := database.DB.Transaction(func(tx *gorm.DB) error {
		q := tx
		if tx.Dialector.Name() == "postgres" {
			q = tx.Clauses(clause.Locking{Strength: "UPDATE"})
		}
		if err := q.Where("id = ? AND chef_id = ?", requestID, chef.ID).First(&approval).Error; err != nil {
			return errApprovalNotFound
		}
		if approval.Type == models.ApprovalKitchenOnboarding || !approval.AcceptsReminders() {
			return errApprovalDecided
		}
		if !approval.CanRemindAt(now) {
			return errApprovalTooSoon
		}

		approval.ReminderCount++
		approval.LastRemindedAt = &now
		updates := map[string]any{
			"reminder_count":   approval.ReminderCount,
			"last_reminded_at": &now,
		}
		// Stamp escalation exactly once — on the bump that crosses the threshold.
		// COALESCE-style guard via the nil check: re-stamping on every later bump
		// would keep moving "escalated since", which is the one thing the admin
		// panel sorts and triages on.
		if approval.IsEscalated() && approval.EscalatedAt == nil {
			approval.EscalatedAt = &now
			updates["escalated_at"] = &now
			escalatedNow = true
		}
		if err := tx.Model(&models.ApprovalRequest{}).Where("id = ?", approval.ID).
			Updates(updates).Error; err != nil {
			return err
		}

		// Staged in the SAME tx (transactional outbox) so the admin ping cannot be
		// lost if the process dies right after the bump commits — the entire point
		// of the bump is that someone finds out.
		return services.EnqueueEvent(tx, services.SubjectApprovalReminded, "approval.reminded", userID, map[string]interface{}{
			"approval_id":    approval.ID.String(),
			"type":           string(approval.Type),
			"chef_id":        chef.ID.String(),
			"title":          approval.Title,
			"reminder_count": approval.ReminderCount,
			"escalated":      approval.IsEscalated(),
			"waiting_hours":  int(now.Sub(approval.CreatedAt).Hours()),
		})
	})

	switch {
	case errors.Is(txErr, errApprovalNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "Request not found"})
		return
	case errors.Is(txErr, errApprovalDecided):
		c.JSON(http.StatusConflict, gin.H{"error": "This request has already been decided"})
		return
	case errors.Is(txErr, errApprovalTooSoon):
		// 429 + the unlock time, so a client that raced its own countdown can
		// resync instead of guessing.
		next := approval.NextReminderAt()
		c.JSON(http.StatusTooManyRequests, gin.H{
			"error":        "You can remind again later",
			"nextRemindAt": next,
		})
		return
	case txErr != nil:
		log.Printf("approval remind failed for %s: %v", requestID, txErr)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not send the reminder"})
		return
	}

	// In-app notification for admins, mirroring the chef-responded path. Escalated
	// bumps say so in the title: an admin triaging a list needs to see WHICH of
	// these has been ignored for days.
	title := "Reminder: " + approval.Title
	if approval.IsEscalated() {
		title = "ESCALATED: " + approval.Title
	}
	var admins []models.User
	database.DB.Where("role = ?", models.RoleAdmin).Find(&admins)
	for _, admin := range admins {
		database.DB.Create(&models.Notification{
			UserID: admin.ID,
			Type:   "approval_reminded",
			Title:  title,
			Message: fmt.Sprintf("%s has been waiting %d day(s) — reminder #%d",
				chef.BusinessName, int(now.Sub(approval.CreatedAt).Hours()/24), approval.ReminderCount),
		})
	}

	services.LogAudit(c, "chef.approval.remind", "approval_request", approval.ID.String(), nil,
		gin.H{"reminderCount": approval.ReminderCount, "escalated": approval.IsEscalated(), "escalatedNow": escalatedNow})

	approval.PopulateReminderFields(now)
	c.JSON(http.StatusOK, gin.H{
		"message":   "Reminder sent",
		"escalated": approval.IsEscalated(),
		"data":      approval,
	})
}

// Resolve the current application from the authenticated owner, never a client ID.
func RemindKitchenReview(c *gin.Context) {
	owner, ok := middleware.GetUserID(c)
	if !ok {
		c.Status(http.StatusUnauthorized)
		return
	}
	db := database.DB.WithContext(c.Request.Context())
	var a models.ApprovalRequest
	err := db.Select("id").Where("submitted_by_id = ? AND type = ?", owner, models.ApprovalKitchenOnboarding).
		Order("created_at DESC").First(&a).Error
	if err == nil {
		err = services.RemindKitchen(db, a.ID, owner, time.Now())
	}
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound), errors.Is(err, services.ErrReviewClosed):
		c.Status(http.StatusConflict)
	case errors.Is(err, services.ErrReviewCooldown):
		c.Status(http.StatusTooManyRequests)
	case err != nil:
		c.Status(http.StatusServiceUnavailable)
	default:
		c.JSON(http.StatusOK, gin.H{"sent": true})
	}
}
