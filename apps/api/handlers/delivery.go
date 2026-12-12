package handlers

import (
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/config"
	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"golang.org/x/time/rate"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type DeliveryHandler struct {
	locationRateLimit map[uuid.UUID]*rate.Limiter
	locationRateMu    sync.RWMutex
}

func NewDeliveryHandler() *DeliveryHandler {
	return &DeliveryHandler{
		locationRateLimit: make(map[uuid.UUID]*rate.Limiter),
	}
}

// getLocationLimiter returns (or creates) a per-user rate limiter allowing 1 location update per 10 seconds.
func (h *DeliveryHandler) getLocationLimiter(userID uuid.UUID) *rate.Limiter {
	h.locationRateMu.RLock()
	limiter, exists := h.locationRateLimit[userID]
	h.locationRateMu.RUnlock()
	if !exists {
		limiter = rate.NewLimiter(rate.Every(10*time.Second), 1)
		h.locationRateMu.Lock()
		h.locationRateLimit[userID] = limiter
		h.locationRateMu.Unlock()
	}
	return limiter
}

// GetProfile returns the delivery partner profile for the authenticated user
func (h *DeliveryHandler) GetProfile(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var partner models.DeliveryPartner
	if err := database.DB.Preload("User").
		Where("user_id = ?", userID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner profile not found"})
		return
	}

	c.JSON(http.StatusOK, partner.ToDetailResponse())
}

// UpdateProfile updates the delivery partner profile
func (h *DeliveryHandler) UpdateProfile(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var partner models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner profile not found"})
		return
	}

	var req struct {
		VehicleType   *string `json:"vehicleType"`
		VehicleNumber *string `json:"vehicleNumber"`
		LicenseNumber *string `json:"licenseNumber"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if req.VehicleType != nil {
		partner.VehicleType = *req.VehicleType
	}
	if req.VehicleNumber != nil {
		partner.VehicleNumber = *req.VehicleNumber
	}
	if req.LicenseNumber != nil {
		partner.LicenseNumber = *req.LicenseNumber
	}

	if err := database.DB.Save(&partner).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update profile"})
		return
	}

	c.JSON(http.StatusOK, partner.ToDetailResponse())
}

// GetStats returns dashboard statistics for the delivery partner
func (h *DeliveryHandler) GetStats(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var partner models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner profile not found"})
		return
	}

	// Today's stats
	today := services.CapacityDay(time.Now(), services.DriverLocation(&partner))
	var todayDeliveries int64
	var todayEarnings float64

	database.DB.Model(&models.Delivery{}).Joins("JOIN orders ON orders.id=deliveries.order_id").Where("orders.currency=?", strings.ToUpper(services.CurrencyForCountry(partner.PayoutCountry))).
		Where("delivery_partner_id = ? AND deliveries.status = ? AND deliveries.delivered_at >= ?",
			partner.ID, models.DeliveryDelivered, today).
		Count(&todayDeliveries)

	database.DB.Model(&models.Delivery{}).Joins("JOIN orders ON orders.id=deliveries.order_id").Where("orders.currency=?", strings.ToUpper(services.CurrencyForCountry(partner.PayoutCountry))).
		Where("delivery_partner_id = ? AND deliveries.status = ? AND deliveries.delivered_at >= ?",
			partner.ID, models.DeliveryDelivered, today).
		Select("COALESCE(SUM(total_payout), 0)").
		Scan(&todayEarnings)

	// This week stats
	weekStart := today.AddDate(0, 0, -int(today.Weekday()))
	var weekDeliveries int64
	var weekEarnings float64

	database.DB.Model(&models.Delivery{}).Joins("JOIN orders ON orders.id=deliveries.order_id").Where("orders.currency=?", strings.ToUpper(services.CurrencyForCountry(partner.PayoutCountry))).
		Where("delivery_partner_id = ? AND deliveries.status = ? AND deliveries.delivered_at >= ?",
			partner.ID, models.DeliveryDelivered, weekStart).
		Count(&weekDeliveries)

	database.DB.Model(&models.Delivery{}).Joins("JOIN orders ON orders.id=deliveries.order_id").Where("orders.currency=?", strings.ToUpper(services.CurrencyForCountry(partner.PayoutCountry))).
		Where("delivery_partner_id = ? AND deliveries.status = ? AND deliveries.delivered_at >= ?",
			partner.ID, models.DeliveryDelivered, weekStart).
		Select("COALESCE(SUM(total_payout), 0)").
		Scan(&weekEarnings)

	// This month stats
	monthStart := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, today.Location())
	var monthDeliveries int64
	var monthEarnings float64

	database.DB.Model(&models.Delivery{}).Joins("JOIN orders ON orders.id=deliveries.order_id").Where("orders.currency=?", strings.ToUpper(services.CurrencyForCountry(partner.PayoutCountry))).
		Where("delivery_partner_id = ? AND deliveries.status = ? AND deliveries.delivered_at >= ?",
			partner.ID, models.DeliveryDelivered, monthStart).
		Count(&monthDeliveries)

	database.DB.Model(&models.Delivery{}).Joins("JOIN orders ON orders.id=deliveries.order_id").Where("orders.currency=?", strings.ToUpper(services.CurrencyForCountry(partner.PayoutCountry))).
		Where("delivery_partner_id = ? AND deliveries.status = ? AND deliveries.delivered_at >= ?",
			partner.ID, models.DeliveryDelivered, monthStart).
		Select("COALESCE(SUM(total_payout), 0)").
		Scan(&monthEarnings)

	// Active delivery count
	var activeDeliveries int64
	database.DB.Model(&models.Delivery{}).Joins("JOIN orders ON orders.id=deliveries.order_id").Where("orders.currency=?", strings.ToUpper(services.CurrencyForCountry(partner.PayoutCountry))).
		Where("delivery_partner_id = ? AND deliveries.status IN ?",
			partner.ID, []models.DeliveryStatus{
				models.DeliveryAssigned,
				models.DeliveryPickedUp,
				models.DeliveryInTransit,
			}).
		Count(&activeDeliveries)

	// Available deliveries count (orders ready but unassigned)
	var availableCount int64
	database.DB.Model(&models.Order{}).
		Where("status = ? AND delivery_id IS NULL", models.OrderStatusReady).
		Where("chef_id IN (SELECT id FROM chef_profiles WHERE COALESCE(NULLIF(payout_country,''),'IN') = ?)", driverCountryCode(partner.PayoutCountry)).
		Where("currency = ? AND mode = ?", strings.ToUpper(services.CurrencyForCountry(partner.PayoutCountry)), models.ChefModeLive).
		Count(&availableCount)

	c.JSON(http.StatusOK, gin.H{
		"currency": strings.ToUpper(services.CurrencyForCountry(partner.PayoutCountry)),
		"timezone": services.DriverLocation(&partner).String(),
		"partner": gin.H{
			"id":       partner.ID,
			"isOnline": partner.IsOnline,
			"rating":   partner.Rating,
		},
		"today": gin.H{
			"deliveries": todayDeliveries,
			"earnings":   todayEarnings,
		},
		"week": gin.H{
			"deliveries": weekDeliveries,
			"earnings":   weekEarnings,
		},
		"month": gin.H{
			"deliveries": monthDeliveries,
			"earnings":   monthEarnings,
		},
		"active":          activeDeliveries,
		"availableOrders": availableCount,
		"totalDeliveries": partner.TotalDeliveries,
		"totalReviews":    partner.TotalReviews,
	})
}

// ToggleOnline toggles the delivery partner's online/offline status
func (h *DeliveryHandler) ToggleOnline(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var partner models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner profile not found"})
		return
	}

	var req struct {
		IsOnline bool `json:"isOnline"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	partner.IsOnline = req.IsOnline
	if err := database.DB.Save(&partner).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update status"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"isOnline": partner.IsOnline,
	})
}

// UpdateLocation updates the delivery partner's current location.
// Rate-limited to 1 request per 10 seconds per user (HTTP 429 on excess).
func (h *DeliveryHandler) UpdateLocation(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	// Per-user rate limit: 1 update per 10 seconds to prevent DB saturation from background GPS polling.
	limiter := h.getLocationLimiter(userID)
	if !limiter.Allow() {
		c.JSON(http.StatusTooManyRequests, gin.H{
			"error":   "location_rate_limit",
			"message": "Location update rate limit exceeded. Wait 10 seconds between updates.",
		})
		return
	}

	var partner models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner profile not found"})
		return
	}

	var req struct {
		Latitude  float64 `json:"latitude" binding:"required"`
		Longitude float64 `json:"longitude" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	partner.CurrentLatitude = req.Latitude
	partner.CurrentLongitude = req.Longitude

	if err := database.DB.Save(&partner).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update location"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"status": "ok"})

	// Non-blocking NATS publish: find the active delivery for this partner and fan-out the location event.
	partnerID := partner.ID
	go func() {
		var delivery models.Delivery
		if err := database.DB.Select("id").
			Where("delivery_partner_id = ? AND status NOT IN ?", partnerID,
				[]string{string(models.DeliveryDelivered), string(models.DeliveryCancelled), string(models.DeliveryFailed)}).
			First(&delivery).Error; err != nil {
			// No active delivery — location event not needed.
			return
		}
		deliveryID := delivery.ID.String()
		subject := fmt.Sprintf("%s.%s", services.SubjectDeliveryLocation, deliveryID)
		payload := map[string]interface{}{
			"deliveryId": deliveryID,
			"latitude":   req.Latitude,
			"longitude":  req.Longitude,
			"timestamp":  time.Now().UTC().Format(time.RFC3339),
		}
		if err := services.GetNATSClient().Publish(subject, payload); err != nil {
			log.Printf("Failed to publish location event for delivery %s: %v", deliveryID, err)
		}
	}()
}

// GetCurrentDelivery returns the current active delivery
func (h *DeliveryHandler) GetCurrentDelivery(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var partner models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner profile not found"})
		return
	}

	var delivery models.Delivery
	err := database.DB.Preload("Order").Preload("Order.Items").Preload("Order.Chef.User").Preload("Order.Customer").Preload("Order.Chef").
		Where("delivery_partner_id = ? AND status IN ?",
			partner.ID, []models.DeliveryStatus{
				models.DeliveryAssigned,
				models.DeliveryAtPickup,
				models.DeliveryPickedUp,
				models.DeliveryInTransit,
				models.DeliveryAtDropoff,
			}).
		Order("assigned_at DESC").
		First(&delivery).Error

	if err != nil {
		c.JSON(http.StatusOK, gin.H{"delivery": nil})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"delivery": activeDeliveryResponse(&delivery),
	})
}

// GetAvailableDeliveries returns orders ready for pickup that haven't been assigned
func (h *DeliveryHandler) GetAvailableDeliveries(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var partner models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner profile not found"})
		return
	}

	if !partner.IsVerified {
		c.JSON(http.StatusForbidden, gin.H{"error": "Account not verified yet"})
		return
	}

	if !partner.IsOnline {
		c.JSON(http.StatusOK, gin.H{
			"data":    []interface{}{},
			"message": "Go online to see available deliveries",
		})
		return
	}

	// Find orders that are ready for pickup and don't have a delivery assigned
	var orders []models.Order
	query := database.DB.Preload("Items").Preload("Chef").
		Where("status = ? AND delivery_id IS NULL", models.OrderStatusReady).
		Where("chef_id IN (SELECT id FROM chef_profiles WHERE COALESCE(NULLIF(payout_country,''),'IN') = ?)", driverCountryCode(partner.PayoutCountry)).
		Where("currency = ? AND mode = ?", strings.ToUpper(services.CurrencyForCountry(partner.PayoutCountry)), models.ChefModeLive)

	// If partner has location, sort by distance
	if partner.CurrentLatitude != 0 && partner.CurrentLongitude != 0 {
		// Simple distance ordering using Haversine approximation
		query = query.Order("created_at ASC")
	} else {
		query = query.Order("created_at ASC")
	}

	if err := query.Limit(20).Find(&orders).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch available deliveries"})
		return
	}

	type AvailableDelivery struct {
		Currency        string    `json:"currency"`
		OrderID         uuid.UUID `json:"orderId"`
		OrderNumber     string    `json:"orderNumber"`
		ChefName        string    `json:"chefName"`
		ItemCount       int       `json:"itemCount"`
		PickupAddress   string    `json:"pickupAddress"`
		DropoffAddress  string    `json:"dropoffAddress"`
		Distance        float64   `json:"distance"`
		EstimatedPayout float64   `json:"estimatedPayout"`
		CreatedAt       time.Time `json:"createdAt"`
	}

	available := make([]AvailableDelivery, 0, len(orders))
	for _, order := range orders {
		distance := 0.0
		if partner.CurrentLatitude != 0 && order.Chef.Latitude != 0 {
			distance = haversine(
				partner.CurrentLatitude, partner.CurrentLongitude,
				order.Chef.Latitude, order.Chef.Longitude,
			)
		}

		available = append(available, AvailableDelivery{
			Currency:        order.Currency,
			OrderID:         order.ID,
			OrderNumber:     order.OrderNumber,
			ChefName:        order.Chef.BusinessName,
			ItemCount:       len(order.Items),
			PickupAddress:   order.Chef.AddressLine1 + ", " + order.Chef.City,
			DropoffAddress:  order.DeliveryAddressLine1 + ", " + order.DeliveryAddressCity,
			Distance:        distance,
			EstimatedPayout: order.DeliveryFee + order.DriverTip, // 100% — subscription model, no platform cut
			CreatedAt:       order.CreatedAt,
		})
	}

	c.JSON(http.StatusOK, gin.H{"data": available})
}

// AcceptDelivery accepts a delivery assignment for an order
func (h *DeliveryHandler) AcceptDelivery(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)
	orderID := c.Param("id")

	orderUUID, err := uuid.Parse(orderID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}

	var partner models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner profile not found"})
		return
	}

	if !partner.IsVerified {
		c.JSON(http.StatusForbidden, gin.H{"error": "Account not verified"})
		return
	}

	if !partner.IsOnline {
		c.JSON(http.StatusBadRequest, gin.H{"error": "You must be online to accept deliveries"})
		return
	}

	// Check for existing active delivery
	var activeCount int64
	database.DB.Model(&models.Delivery{}).
		Where("delivery_partner_id = ? AND status IN ?",
			partner.ID, []models.DeliveryStatus{
				models.DeliveryAssigned,
				models.DeliveryPickedUp,
				models.DeliveryInTransit,
			}).
		Count(&activeCount)

	if activeCount > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "You already have an active delivery"})
		return
	}

	// Start transaction
	tx := database.DB.Begin()

	// Get the order and lock it
	var order models.Order
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Chef").
		Where("id = ? AND status = ? AND delivery_id IS NULL", orderUUID, models.OrderStatusReady).
		First(&order).Error; err != nil {
		tx.Rollback()
		c.JSON(http.StatusNotFound, gin.H{"error": "Order not available for delivery"})
		return
	}

	if models.IsTestMode(order.Mode) || !services.DriverOrderMarketAllowed(partner.PayoutCountry, order.Chef.PayoutCountry, order.Currency) {
		tx.Rollback()
		c.JSON(422, gin.H{"error": "Delivery must match the courier registered country and currency", "code": "market_mismatch"})
		return
	}

	// Calculate distance and estimated duration

	distance := haversine(
		order.Chef.Latitude, order.Chef.Longitude,
		order.DeliveryLatitude, order.DeliveryLongitude,
	)
	estimatedDuration := int(math.Ceil(distance / 0.5)) // ~30km/h average speed, in minutes
	if estimatedDuration < 10 {
		estimatedDuration = 10
	}

	// Create delivery
	delivery := models.Delivery{
		OrderID:             order.ID,
		DeliveryPartnerID:   &partner.ID,
		Status:              models.DeliveryAssigned,
		PickupAddressLine1:  order.Chef.AddressLine1,
		PickupAddressCity:   order.Chef.City,
		PickupLatitude:      order.Chef.Latitude,
		PickupLongitude:     order.Chef.Longitude,
		DropoffAddressLine1: order.DeliveryAddressLine1,
		DropoffAddressCity:  order.DeliveryAddressCity,
		DropoffLatitude:     order.DeliveryLatitude,
		DropoffLongitude:    order.DeliveryLongitude,
		Distance:            distance,
		EstimatedDuration:   estimatedDuration,
		DeliveryFee:         order.DeliveryFee,
		Tip:                 order.DriverTip,
		TotalPayout:         order.DeliveryFee + order.DriverTip, // 100% to driver — subscription model
	}

	// Reuse any existing Delivery row for this order (a retry-reset or cancelled row) —
	// Delivery.OrderID is a hard uniqueIndex, so a second insert would 500 (#579).
	if err := services.AssignDeliveryForOrder(tx, &delivery); err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create delivery"})
		return
	}

	// Update order with delivery reference. Targeted Updates (not a full-row
	// Save(&order)) so this pickup persist can never clobber the payout-hold
	// columns (#460 race 1); it writes only the columns this path owns.
	now := time.Now()
	order.DeliveryID = &delivery.ID
	order.Status = models.OrderStatusPickedUp
	order.PickedUpAt = &now
	order.EstimatedDeliveryTime = estimatedDuration

	if err := tx.Model(&models.Order{}).Where("id = ?", order.ID).Updates(map[string]any{
		"delivery_id":             order.DeliveryID,
		"status":                  order.Status,
		"picked_up_at":            order.PickedUpAt,
		"estimated_delivery_time": order.EstimatedDeliveryTime,
	}).Error; err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update order"})
		return
	}

	// Stage the delivery.assigned event in the same transaction (outbox).
	if err := services.EnqueueEvent(tx, services.SubjectDeliveryAssigned, "delivery.assigned", partner.UserID, map[string]interface{}{
		"delivery_id":  delivery.ID.String(),
		"order_id":     order.ID.String(),
		"order_number": order.OrderNumber,
		"partner_id":   partner.ID.String(),
	}); err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to record delivery event"})
		return
	}

	tx.Commit()

	c.JSON(http.StatusOK, gin.H{
		"delivery": delivery.ToResponse(),
		"message":  "Delivery accepted successfully",
	})
}

// UpdateDeliveryStatus updates the status of a delivery
func (h *DeliveryHandler) UpdateDeliveryStatus(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)
	deliveryID := c.Param("id")

	var partner models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner profile not found"})
		return
	}

	var delivery models.Delivery
	if err := database.DB.Preload("Order").
		Where("id = ? AND delivery_partner_id = ?", deliveryID, partner.ID).
		First(&delivery).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery not found"})
		return
	}

	var req struct {
		Status        models.DeliveryStatus        `json:"status" binding:"required"`
		CancelReason  string                       `json:"cancelReason"`
		FailureReason models.DeliveryFailureReason `json:"failureReason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// A failed/returned delivery MUST carry a structured reason — it drives the suggested
	// fault class the admin confirms before any money moves (#393). Reject free-form only.
	if req.Status == models.DeliveryFailed || req.Status == models.DeliveryReturned {
		if !models.ValidDeliveryFailureReason(req.FailureReason) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "a valid failureReason is required for a failed/returned delivery"})
			return
		}
	}

	// Validate status transitions
	validTransitions := map[models.DeliveryStatus][]models.DeliveryStatus{
		models.DeliveryPending:   {models.DeliveryAssigned, models.DeliveryCancelled},
		models.DeliveryAssigned:  {models.DeliveryAtPickup, models.DeliveryPickedUp, models.DeliveryCancelled},
		models.DeliveryAtPickup:  {models.DeliveryPickedUp, models.DeliveryCancelled},
		models.DeliveryPickedUp:  {models.DeliveryInTransit, models.DeliveryCancelled},
		models.DeliveryInTransit: {models.DeliveryAtDropoff, models.DeliveryDelivered, models.DeliveryCancelled},
		models.DeliveryAtDropoff: {models.DeliveryDelivered, models.DeliveryFailed, models.DeliveryCancelled},
		models.DeliveryFailed:    {models.DeliveryReturned},
	}

	allowed, exists := validTransitions[delivery.Status]
	if !exists {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Delivery is in a terminal state"})
		return
	}

	valid := false
	for _, s := range allowed {
		if s == req.Status {
			valid = true
			break
		}
	}
	if !valid {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid status transition"})
		return
	}

	now := time.Now()
	delivery.Status = req.Status

	switch req.Status {
	case models.DeliveryPickedUp:
		delivery.PickedUpAt = &now
		// Update order status. #631: never resurrect a terminal order. A late own-fleet picked_up
		// report (the order was cancelled/refunded while the driver was still en route) must not
		// flip it back to `delivering` — that un-terminalizes it, which would then let the delivered
		// write below (also guarded) pass and fold it into the weekly statement. Same guard as the
		// delivered write.
		database.DB.Model(&models.Order{}).
			Where("id = ? AND status NOT IN ?", delivery.OrderID, services.ResurrectionTerminalOrderStatuses).
			Updates(map[string]interface{}{
				"status":       models.OrderStatusDelivering,
				"picked_up_at": now,
			})
	case models.DeliveryInTransit:
		// Order stays in delivering status
	case models.DeliveryDelivered:
		delivery.DeliveredAt = &now
		delivery.ActualDuration = int(now.Sub(delivery.AssignedAt).Minutes())
		// Update order status. #631: never resurrect a terminal order — a late/replayed own-fleet
		// `delivered` on a cancelled/refunded/rejected order (customer cancelled while the driver
		// was still out) must not flip it back to delivered (which re-enters it into the weekly
		// statement). Guard the write; RowsAffected 0 on a terminal order. Mirrors the 3PL guard.
		database.DB.Model(&models.Order{}).
			Where("id = ? AND status NOT IN ?", delivery.OrderID, services.ResurrectionTerminalOrderStatuses).
			Updates(map[string]interface{}{
				"status":       models.OrderStatusDelivered,
				"delivered_at": now,
			})
		// If this order belongs to a tiffin meal-plan day, mark the day delivered
		// and release its held chef payout (escrow; gated). No-op otherwise.
		services.MarkMealPlanDayDelivered(delivery.OrderID)
		// If this order is a consolidated group/office order, mark it delivered
		// and release the chef payout (#46). No-op otherwise.
		services.MarkGroupOrderDelivered(delivery.OrderID)
		// Park the regular order's payout in a customer-confirmation hold (#387) —
		// delivery no longer releases funds. No-op for orders without a gateway order
		// id (meal-plan/group settle their own).
		if err := services.SetOrderHoldAwaitingConfirmation(database.DB, delivery.OrderID); err != nil {
			log.Printf("payout-hold: park order %s on courier delivery failed: %v", delivery.OrderID, err)
		}
		services.StartConfirmReceiptFlow(delivery.OrderID)
		// Chef rewards: loyalty points + referral milestone check (idempotent).
		services.OnChefOrderDelivered(database.DB, delivery.OrderID)
		// Update partner stats
		database.DB.Model(&partner).Updates(map[string]interface{}{
			"total_deliveries": partner.TotalDeliveries + 1,
		})

		// Stage the delivery.delivered event durably (outbox) — relay delivers it.
		if err := services.EnqueueEvent(database.DB, services.SubjectDeliveryPickedUp, "delivery.delivered", partner.UserID, map[string]interface{}{
			"delivery_id":  delivery.ID.String(),
			"order_id":     delivery.OrderID.String(),
			"partner_id":   partner.ID.String(),
			"total_payout": delivery.TotalPayout,
		}); err != nil {
			log.Printf("failed to enqueue delivery.delivered event: %v", err)
		}

		// Record earnings for subscription billing (driver)
		go func() {
			var sub models.Subscription
			if err := database.DB.Where("user_id = ? AND subscriber_type = ? AND status IN ?",
				partner.UserID, models.SubscriberDriver,
				[]models.SubscriptionStatus{models.SubStatusTrial, models.SubStatusActive}).
				First(&sub).Error; err == nil {
				services.RecordEarning(partner.UserID, sub.ID, models.EarningDeliveryFee, delivery.DeliveryFee, strings.ToUpper(services.CurrencyForCountry(partner.PayoutCountry)), nil, &delivery.ID)
				if delivery.Tip > 0 {
					services.RecordEarning(partner.UserID, sub.ID, models.EarningTip, delivery.Tip, strings.ToUpper(services.CurrencyForCountry(partner.PayoutCountry)), nil, &delivery.ID)
				}
				services.CheckEarningsThreshold(sub.ID)
			}
		}()

		// Record chef earnings for subscription billing
		go func() {
			var order models.Order
			if err := database.DB.Preload("Chef").First(&order, delivery.OrderID).Error; err == nil {
				var chefSub models.Subscription
				if err := database.DB.Where("user_id = ? AND subscriber_type = ? AND status IN ?",
					order.Chef.UserID, models.SubscriberChef,
					[]models.SubscriptionStatus{models.SubStatusTrial, models.SubStatusActive}).
					First(&chefSub).Error; err == nil {
					services.RecordEarning(order.Chef.UserID, chefSub.ID, models.EarningOrderRevenue, order.Subtotal, order.Currency, &order.ID, nil)
					services.CheckEarningsThreshold(chefSub.ID)
				}
			}
		}()

		// Generate order invoice for the customer
		go func() {
			var fullOrder models.Order
			if err := database.DB.Preload("Items").Preload("Chef").Preload("Customer").
				First(&fullOrder, delivery.OrderID).Error; err == nil {
				if _, err := services.GenerateOrderInvoice(&fullOrder); err != nil {
					log.Printf("Failed to generate order invoice for order %s: %v", delivery.OrderID, err)
				}
			}
		}()

	case models.DeliveryCancelled:
		delivery.CancelledAt = &now
		delivery.CancelReason = req.CancelReason
		// Reset order - remove delivery assignment so another driver can pick up. #631: guard
		// against a terminal order — a cancelled/refunded order can still have a live delivery
		// (the refund paths don't cancel the delivery), so a delivery cancel must not reset it to
		// `ready` (which AcceptDelivery matches on) and let a fresh delivery cycle resurrect it to
		// `delivered` → into the weekly statement. No-op on a terminal order.
		database.DB.Model(&models.Order{}).
			Where("id = ? AND status NOT IN ?", delivery.OrderID, services.ResurrectionTerminalOrderStatuses).
			Updates(map[string]interface{}{
				"status":      models.OrderStatusReady,
				"delivery_id": nil,
			})

	case models.DeliveryFailed, models.DeliveryReturned:
		// Owner's 2-attempt cap (#579): the FIRST failure re-dispatches (reset the same
		// Delivery row + re-open the order — no money moves); a further failure terminalizes
		// into admin fault resolution (open a delivery_failed issue + FREEZE the hold to
		// disputed). The re-dispatch reuses the same row because Delivery.OrderID is a hard
		// uniqueIndex (no second row per order).
		delivery.FailureReason = string(req.FailureReason)
		// Persist the failed/returned status FIRST (before the freeze), so if the freeze
		// below errors and returns 500, the delivery row is still DURABLY failed/returned —
		// the #594 delivery-failure reconcile can then re-drive the freeze instead of the
		// order stranding invisibly. On the retry path the service harmlessly resets this
		// row back to pending.
		if err := database.DB.Model(&models.Delivery{}).Where("id = ?", delivery.ID).
			Updates(map[string]any{"status": req.Status, "failure_reason": delivery.FailureReason}).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to record delivery failure"})
			return
		}
		retried, err := services.RetryOrTerminalizeFailedDelivery(database.DB, &delivery, req.FailureReason, "courier")
		if err != nil {
			log.Printf("delivery-failure: handle order %s: %v", delivery.OrderID, err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to record delivery failure"})
			return
		}
		if retried {
			// The service already reset the delivery row + re-opened the order — do NOT
			// Save the stale (failed) struct over it. Return the re-dispatched row.
			var fresh models.Delivery
			if err := database.DB.First(&fresh, "id = ?", delivery.ID).Error; err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to load delivery"})
				return
			}
			c.JSON(http.StatusOK, gin.H{"delivery": fresh.ToResponse(), "status": "redispatched", "attempt": fresh.AttemptNumber})
			return
		}
		// Cap reached: money frozen. Persist the failed status via the Save below.
	}

	// Persist the delivery's OWN fields only. Omit(clause.Associations) skips GORM's belongs-to
	// auto-save, which otherwise emits a full `INSERT INTO orders (…) ON CONFLICT DO NOTHING` for
	// the preloaded Order on every status change — a wasteful whole-row upsert, and a latent
	// hazard: it carries the STALE preloaded Order, so the only reason it
	// doesn't clobber the #631-guarded order status write above is the PK ON CONFLICT DO NOTHING.
	// Not touching associations makes that guarantee structural, not incidental. #633.
	if err := database.DB.Omit(clause.Associations).Save(&delivery).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update delivery status"})
		return
	}

	c.JSON(http.StatusOK, delivery.ToResponse())
}

// GetDeliveryHistory returns past deliveries for the partner
func (h *DeliveryHandler) GetDeliveryHistory(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var partner models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner profile not found"})
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := (page - 1) * limit
	status := c.Query("status")

	query := database.DB.Where("delivery_partner_id = ?", partner.ID)
	if status != "" {
		query = query.Where("status = ?", status)
	}

	var total int64
	query.Model(&models.Delivery{}).Count(&total)

	var deliveries []models.Delivery
	if err := query.Preload("Order").Preload("Order.Items").Preload("Order.Chef").
		Order("assigned_at DESC").
		Offset(offset).Limit(limit).
		Find(&deliveries).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch delivery history"})
		return
	}

	responses := make([]gin.H, len(deliveries))
	for i, d := range deliveries {
		responses[i] = deliveryDetailResponse(&d)
	}

	c.JSON(http.StatusOK, gin.H{
		"data": responses,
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

// GetEarnings returns earnings breakdown for the delivery partner
func (h *DeliveryHandler) GetEarnings(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var partner models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner profile not found"})
		return
	}

	loc := services.DriverLocation(&partner)
	currency := strings.ToUpper(services.CurrencyForCountry(partner.PayoutCountry))
	now := time.Now().In(loc)
	today := services.CapacityDay(now, loc)
	week := today.AddDate(0, 0, -int(today.Weekday()))
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	period := c.DefaultQuery("period", "week")
	since := week
	switch period {
	case "today", "day":
		since = today
	case "month":
		since = month
	case "all":
		since = time.Time{}
	}
	base := func() *gorm.DB {
		return database.DB.WithContext(c.Request.Context()).Model(&models.Delivery{}).
			Joins("JOIN orders ON orders.id=deliveries.order_id").
			Where("deliveries.delivery_partner_id=? AND deliveries.status=? AND orders.currency=?", partner.ID, models.DeliveryDelivered, currency)
	}
	type totals struct {
		Count                int64
		Earnings, Tips, Fees float64
	}
	sum := func(from time.Time) (totals, error) {
		q := base()
		if !from.IsZero() {
			q = q.Where("deliveries.delivered_at>=?", from)
		}
		var result totals
		err := q.Select("COUNT(*) AS count,COALESCE(SUM(deliveries.total_payout),0) AS earnings,COALESCE(SUM(deliveries.tip),0) AS tips,COALESCE(SUM(deliveries.delivery_fee),0) AS fees").Scan(&result).Error
		return result, err
	}
	selected, err := sum(since)
	if err != nil {
		c.JSON(500, gin.H{"error": "Unable to load earnings"})
		return
	}
	dayTotal, err := sum(today)
	if err != nil {
		c.JSON(500, gin.H{"error": "Unable to load earnings"})
		return
	}
	weekTotal, err := sum(week)
	if err != nil {
		c.JSON(500, gin.H{"error": "Unable to load earnings"})
		return
	}
	monthTotal, err := sum(month)
	if err != nil {
		c.JSON(500, gin.H{"error": "Unable to load earnings"})
		return
	}
	all, err := sum(time.Time{})
	if err != nil {
		c.JSON(500, gin.H{"error": "Unable to load earnings"})
		return
	}
	type dailyEarning struct {
		Date       string  `json:"date"`
		Deliveries int     `json:"deliveries"`
		Earnings   float64 `json:"earnings"`
	}
	daily := []dailyEarning{}
	dayExpr := "TO_CHAR(deliveries.delivered_at AT TIME ZONE '" + loc.String() + "', 'YYYY-MM-DD')"
	q := base()
	if !since.IsZero() {
		q = q.Where("deliveries.delivered_at>=?", since)
	}
	if err := q.Select(dayExpr + " AS date,COUNT(*) AS deliveries,COALESCE(SUM(deliveries.total_payout),0) AS earnings").Group(dayExpr).Order("date DESC").Limit(30).Scan(&daily).Error; err != nil {
		c.JSON(500, gin.H{"error": "Unable to load earnings calendar"})
		return
	}
	c.JSON(200, gin.H{"period": period, "currency": currency, "timezone": loc.String(), "totalDeliveries": selected.Count, "totalEarnings": selected.Earnings, "totalTips": selected.Tips, "deliveryFees": selected.Fees, "avgPerDelivery": safeDiv(selected.Earnings, float64(selected.Count)), "daily": daily, "today": dayTotal.Earnings, "week": weekTotal.Earnings, "month": monthTotal.Earnings, "total": all.Earnings})
}

// Onboarding registers a new delivery partner profile
func (h *DeliveryHandler) Onboarding(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	// Check if already has a partner profile
	var existingPartner models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&existingPartner).Error; err == nil {
		c.JSON(http.StatusConflict, gin.H{"error": "Delivery partner profile already exists"})
		return
	}

	var req struct {
		VehicleType   string `json:"vehicleType" binding:"required"`
		VehicleNumber string `json:"vehicleNumber" binding:"required"`
		LicenseNumber string `json:"licenseNumber" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	partner := models.DeliveryPartner{
		UserID:        userID,
		VehicleType:   req.VehicleType,
		VehicleNumber: req.VehicleNumber,
		LicenseNumber: req.LicenseNumber,
		IsVerified:    false,
		IsActive:      true,
		IsOnline:      false,
	}

	if err := database.DB.Create(&partner).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create delivery partner profile"})
		return
	}

	// Update user role to delivery
	database.DB.Model(&models.User{}).Where("id = ?", userID).Update("role", models.RoleDelivery)

	c.JSON(http.StatusCreated, partner.ToDetailResponse())
}

// GetOnboardingStatus returns the delivery partner onboarding status
func (h *DeliveryHandler) GetOnboardingStatus(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var partner models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&partner).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{
			"completed":  false,
			"status":     "not_started",
			"isVerified": false,
		})
		return
	}

	status := "pending_verification"
	if partner.IsVerified {
		status = "approved"
	}

	c.JSON(http.StatusOK, gin.H{
		"completed":  partner.IsVerified,
		"status":     status,
		"isVerified": partner.IsVerified,
		"profile": gin.H{
			"vehicleType":   partner.VehicleType,
			"vehicleNumber": partner.VehicleNumber,
			"licenseNumber": partner.LicenseNumber,
		},
	})
}

// --- Admin endpoints for delivery management ---

// AdminGetDeliveryPartners returns all delivery partners (admin only)
func (h *DeliveryHandler) AdminGetDeliveryPartners(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	offset := (page - 1) * limit
	status := c.Query("status")
	search := c.Query("search")

	query := database.DB.Preload("User")

	if status == "verified" {
		query = query.Where("is_verified = ?", true)
	} else if status == "pending" {
		query = query.Where("is_verified = ?", false)
	} else if status == "online" {
		query = query.Where("is_online = ? AND is_verified = ?", true, true)
	}

	if search != "" {
		query = query.Joins("JOIN users ON users.id = delivery_partners.user_id").
			Where("users.first_name ILIKE ? OR users.last_name ILIKE ? OR users.email ILIKE ? OR delivery_partners.vehicle_number ILIKE ?",
				"%"+search+"%", "%"+search+"%", "%"+search+"%", "%"+search+"%")
	}

	var total int64
	query.Model(&models.DeliveryPartner{}).Count(&total)

	var partners []models.DeliveryPartner
	if err := query.Order("created_at DESC").
		Offset(offset).Limit(limit).
		Find(&partners).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch delivery partners"})
		return
	}

	responses := make([]gin.H, len(partners))
	for i, p := range partners {
		responses[i] = gin.H{
			"id":              p.ID,
			"userId":          p.UserID,
			"name":            p.User.FirstName + " " + p.User.LastName,
			"email":           maskEmail(p.User.Email),
			"phone":           maskPhone(p.User.Phone),
			"vehicleType":     p.VehicleType,
			"vehicleNumber":   maskID(p.VehicleNumber),
			"isVerified":      p.IsVerified,
			"isOnline":        p.IsOnline,
			"isActive":        p.IsActive,
			"rating":          p.Rating,
			"totalDeliveries": p.TotalDeliveries,
			"createdAt":       p.CreatedAt,
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"data": responses,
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

// AdminVerifyPartner verifies a delivery partner
func (h *DeliveryHandler) AdminVerifyPartner(c *gin.Context) {
	partnerID := c.Param("id")

	var partner models.DeliveryPartner
	if err := database.DB.Where("id = ?", partnerID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner not found"})
		return
	}

	adminUserID, _ := middleware.GetUserID(c)

	now := time.Now()
	partner.IsVerified = true
	partner.VerifiedAt = &now
	partner.VerificationStatus = models.VerificationApproved
	partner.VerifiedByID = &adminUserID

	if err := database.DB.Save(&partner).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify partner"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Delivery partner verified", "id": partner.ID})
}

// AdminSuspendPartner suspends a delivery partner
func (h *DeliveryHandler) AdminSuspendPartner(c *gin.Context) {
	partnerID := c.Param("id")

	var partner models.DeliveryPartner
	if err := database.DB.Where("id = ?", partnerID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner not found"})
		return
	}

	partner.IsActive = false
	partner.IsOnline = false

	if err := database.DB.Save(&partner).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to suspend partner"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Delivery partner suspended", "id": partner.ID})
}

// AdminGetDeliveryStats returns platform-wide delivery statistics
func (h *DeliveryHandler) AdminGetDeliveryStats(c *gin.Context) {
	var totalPartners int64
	var verifiedPartners int64
	var onlinePartners int64
	var totalDeliveries int64
	var activeDeliveries int64

	database.DB.Model(&models.DeliveryPartner{}).Count(&totalPartners)
	database.DB.Model(&models.DeliveryPartner{}).Where("is_verified = ?", true).Count(&verifiedPartners)
	database.DB.Model(&models.DeliveryPartner{}).Where("is_online = ? AND is_verified = ?", true, true).Count(&onlinePartners)
	database.DB.Model(&models.Delivery{}).Where("status = ?", models.DeliveryDelivered).Count(&totalDeliveries)
	database.DB.Model(&models.Delivery{}).
		Where("status IN ?", []models.DeliveryStatus{
			models.DeliveryAssigned, models.DeliveryPickedUp, models.DeliveryInTransit,
		}).Count(&activeDeliveries)

	// Today's stats
	today := time.Now().Truncate(24 * time.Hour)
	var todayDeliveries int64
	var todayEarnings float64
	database.DB.Model(&models.Delivery{}).
		Where("status = ? AND deliveries.delivered_at >= ?", models.DeliveryDelivered, today).
		Count(&todayDeliveries)
	database.DB.Model(&models.Delivery{}).
		Where("status = ? AND deliveries.delivered_at >= ?", models.DeliveryDelivered, today).
		Select("COALESCE(SUM(total_payout), 0)").Scan(&todayEarnings)

	c.JSON(http.StatusOK, gin.H{
		"totalPartners":    totalPartners,
		"verifiedPartners": verifiedPartners,
		"onlinePartners":   onlinePartners,
		"totalDeliveries":  totalDeliveries,
		"activeDeliveries": activeDeliveries,
		"todayDeliveries":  todayDeliveries,
		"todayEarnings":    todayEarnings,
	})
}

// AdminListDeliveries returns paginated delivery records for admin dashboard
func (h *DeliveryHandler) AdminListDeliveries(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	statusFilter := c.Query("status")

	if page < 1 {
		page = 1
	}
	if limit > 100 {
		limit = 100
	}
	offset := (page - 1) * limit

	query := database.DB.Model(&models.Delivery{}).
		Preload("Order").
		Preload("Order.Chef").
		Preload("DeliveryPartner.User")

	if statusFilter != "" {
		query = query.Where("status = ?", statusFilter)
	}

	var total int64
	query.Count(&total)

	var deliveries []models.Delivery
	query.Order("assigned_at DESC").Offset(offset).Limit(limit).Find(&deliveries)

	responses := make([]gin.H, len(deliveries))
	for i, d := range deliveries {
		resp := gin.H{
			"id":       d.ID,
			"orderId":  d.OrderID,
			"status":   d.Status,
			"distance": d.Distance,
			"pickup": gin.H{
				"address": d.PickupAddressLine1,
				"city":    d.PickupAddressCity,
			},
			"dropoff": gin.H{
				"address": d.DropoffAddressLine1,
				"city":    d.DropoffAddressCity,
			},
			"deliveryFee":  d.DeliveryFee,
			"tip":          d.Tip,
			"totalPayout":  d.TotalPayout,
			"assignedAt":   d.AssignedAt,
			"pickedUpAt":   d.PickedUpAt,
			"deliveredAt":  d.DeliveredAt,
			"cancelledAt":  d.CancelledAt,
			"cancelReason": d.CancelReason,
		}
		if d.Order.ID != uuid.Nil {
			resp["orderNumber"] = d.Order.OrderNumber
			resp["orderTotal"] = d.Order.Total
			resp["orderStatus"] = d.Order.Status
			if d.Order.Chef.ID != uuid.Nil {
				resp["chefName"] = d.Order.Chef.BusinessName
			}
		}
		if d.DeliveryPartner.ID != uuid.Nil {
			resp["driverName"] = d.DeliveryPartner.User.FirstName + " " + d.DeliveryPartner.User.LastName
			resp["driverPhone"] = maskPhone(d.DeliveryPartner.User.Phone)
			resp["vehicleType"] = d.DeliveryPartner.VehicleType
		}
		responses[i] = resp
	}

	c.JSON(http.StatusOK, gin.H{
		"data": responses,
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

// --- Helper functions ---

func deliveryDetailResponse(d *models.Delivery) gin.H {
	resp := gin.H{
		"id":                d.ID,
		"orderId":           d.OrderID,
		"deliveryPartnerId": d.DeliveryPartnerID,
		"status":            d.Status,
		"pickup": gin.H{
			"address":   d.PickupAddressLine1,
			"city":      d.PickupAddressCity,
			"latitude":  d.PickupLatitude,
			"longitude": d.PickupLongitude,
		},
		"dropoff": gin.H{
			"address":   d.DropoffAddressLine1,
			"city":      d.DropoffAddressCity,
			"latitude":  d.DropoffLatitude,
			"longitude": d.DropoffLongitude,
		},
		"distance":          d.Distance,
		"estimatedDuration": d.EstimatedDuration,
		"actualDuration":    d.ActualDuration,
		"deliveryFee":       d.DeliveryFee,
		"tip":               d.Tip,
		"totalPayout":       d.TotalPayout,
		"currency":          d.Order.Currency,
		"timezone":          d.Order.Timezone,
		"assignedAt":        d.AssignedAt,
		"pickedUpAt":        d.PickedUpAt,
		"deliveredAt":       d.DeliveredAt,
	}

	if d.Order.ID != uuid.Nil {
		resp["order"] = gin.H{
			"id":                   d.Order.ID,
			"orderNumber":          d.Order.OrderNumber,
			"status":               d.Order.Status,
			"total":                d.Order.Total,
			"itemCount":            len(d.Order.Items),
			"items":                d.Order.Items,
			"specialInstructions":  d.Order.SpecialInstructions,
			"deliveryInstructions": d.Order.DeliveryInstructions,
		}
		if d.Order.Chef.ID != uuid.Nil {
			resp["chef"] = gin.H{
				"name": d.Order.Chef.BusinessName,
			}
		}
	}

	return resp
}

// haversine calculates the distance between two lat/long coordinates in km
func haversine(lat1, lon1, lat2, lon2 float64) float64 {
	const R = 6371 // Earth's radius in km
	dLat := (lat2 - lat1) * math.Pi / 180
	dLon := (lon2 - lon1) * math.Pi / 180
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*math.Pi/180)*math.Cos(lat2*math.Pi/180)*
			math.Sin(dLon/2)*math.Sin(dLon/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return R * c
}

func safeDiv(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return math.Round(a/b*100) / 100
}

// --- Fleet Management endpoints (for fleet managers via delivery portal) ---

// FleetOverview returns online/offline counts, active deliveries, and unassigned queue depth
func (h *DeliveryHandler) FleetOverview(c *gin.Context) {
	var totalPartners int64
	var onlinePartners int64
	var offlinePartners int64
	var activeDeliveries int64
	var unassignedOrders int64
	var verifiedPartners int64
	var pendingVerification int64

	database.DB.Model(&models.DeliveryPartner{}).Where("is_active = ?", true).Count(&totalPartners)
	database.DB.Model(&models.DeliveryPartner{}).Where("is_online = ? AND is_active = ?", true, true).Count(&onlinePartners)
	database.DB.Model(&models.DeliveryPartner{}).Where("is_online = ? AND is_active = ?", false, true).Count(&offlinePartners)
	database.DB.Model(&models.DeliveryPartner{}).Where("is_verified = ? AND is_active = ?", true, true).Count(&verifiedPartners)
	database.DB.Model(&models.DeliveryPartner{}).Where("verification_status = ?", models.VerificationPending).Count(&pendingVerification)

	database.DB.Model(&models.Delivery{}).
		Where("status IN ?", []models.DeliveryStatus{
			models.DeliveryAssigned, models.DeliveryAtPickup, models.DeliveryPickedUp,
			models.DeliveryInTransit, models.DeliveryAtDropoff,
		}).Count(&activeDeliveries)

	database.DB.Model(&models.Order{}).
		Where("status = ? AND delivery_id IS NULL", models.OrderStatusReady).
		Count(&unassignedOrders)

	// Today's completed
	today := time.Now().Truncate(24 * time.Hour)
	var todayCompleted int64
	var todayEarnings float64
	database.DB.Model(&models.Delivery{}).
		Where("status = ? AND deliveries.delivered_at >= ?", models.DeliveryDelivered, today).
		Count(&todayCompleted)
	database.DB.Model(&models.Delivery{}).
		Where("status = ? AND deliveries.delivered_at >= ?", models.DeliveryDelivered, today).
		Select("COALESCE(SUM(total_payout), 0)").Scan(&todayEarnings)

	c.JSON(http.StatusOK, gin.H{
		"totalPartners":       totalPartners,
		"onlinePartners":      onlinePartners,
		"offlinePartners":     offlinePartners,
		"verifiedPartners":    verifiedPartners,
		"pendingVerification": pendingVerification,
		"activeDeliveries":    activeDeliveries,
		"unassignedOrders":    unassignedOrders,
		"todayCompleted":      todayCompleted,
		"todayEarnings":       todayEarnings,
	})
}

// GetPartnerDetail returns full detail for a delivery partner including documents and metrics
func (h *DeliveryHandler) GetPartnerDetail(c *gin.Context) {
	partnerID := c.Param("id")

	var partner models.DeliveryPartner
	if err := database.DB.Preload("User").Preload("Documents").
		Where("id = ?", partnerID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner not found"})
		return
	}

	// Get active delivery count
	var activeCount int64
	database.DB.Model(&models.Delivery{}).
		Where("delivery_partner_id = ? AND status IN ?", partner.ID,
			[]models.DeliveryStatus{models.DeliveryAssigned, models.DeliveryAtPickup, models.DeliveryPickedUp, models.DeliveryInTransit, models.DeliveryAtDropoff}).
		Count(&activeCount)

	resp := partner.ToDetailResponse()
	// Fleet managers get a PII-masked view (email/phone/licence/vehicle/emergency
	// redacted), consistent with the fleet list endpoint. Only a platform admin
	// sees the full contact record. (#468 LOW: unmasked driver PII to fleet.)
	if role, _ := middleware.GetUserRole(c); role != models.RoleAdmin {
		resp = maskPartnerDetailPII(resp)
	}
	c.JSON(http.StatusOK, gin.H{
		"partner":          resp,
		"activeDeliveries": activeCount,
	})
}

// ManualAssignDelivery allows a fleet manager to manually assign an order to a partner
func (h *DeliveryHandler) ManualAssignDelivery(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)
	partnerID := c.Param("id")

	var req struct {
		OrderID string `json:"orderId" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	orderUUID, err := uuid.Parse(req.OrderID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}

	var partner models.DeliveryPartner
	if err := database.DB.Where("id = ?", partnerID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner not found"})
		return
	}

	if !partner.IsVerified || !partner.IsActive {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Partner is not verified or active"})
		return
	}

	// Check concurrent delivery limit
	var activeCount int64
	database.DB.Model(&models.Delivery{}).
		Where("delivery_partner_id = ? AND status IN ?", partner.ID,
			[]models.DeliveryStatus{models.DeliveryAssigned, models.DeliveryAtPickup, models.DeliveryPickedUp, models.DeliveryInTransit, models.DeliveryAtDropoff}).
		Count(&activeCount)

	if int(activeCount) >= partner.MaxConcurrent {
		c.JSON(http.StatusConflict, gin.H{"error": "Partner has reached maximum concurrent deliveries"})
		return
	}

	tx := database.DB.Begin()

	var order models.Order
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Chef").
		Where("id = ? AND status = ? AND delivery_id IS NULL", orderUUID, models.OrderStatusReady).
		First(&order).Error; err != nil {
		tx.Rollback()
		c.JSON(http.StatusNotFound, gin.H{"error": "Order not available for delivery"})
		return
	}

	if models.IsTestMode(order.Mode) || !services.DriverOrderMarketAllowed(partner.PayoutCountry, order.Chef.PayoutCountry, order.Currency) {
		tx.Rollback()
		c.JSON(422, gin.H{"error": "Delivery must match the courier registered country and currency", "code": "market_mismatch"})
		return
	}

	distance := haversine(
		order.Chef.Latitude, order.Chef.Longitude,
		order.DeliveryLatitude, order.DeliveryLongitude,
	)
	estimatedDuration := int(math.Ceil(distance / 0.5))
	if estimatedDuration < 10 {
		estimatedDuration = 10
	}

	delivery := models.Delivery{
		OrderID:             order.ID,
		DeliveryPartnerID:   &partner.ID,
		Status:              models.DeliveryAssigned,
		AssignmentType:      models.AssignmentManual,
		AssignedByID:        &userID,
		PickupAddressLine1:  order.Chef.AddressLine1,
		PickupAddressCity:   order.Chef.City,
		PickupLatitude:      order.Chef.Latitude,
		PickupLongitude:     order.Chef.Longitude,
		DropoffAddressLine1: order.DeliveryAddressLine1,
		DropoffAddressCity:  order.DeliveryAddressCity,
		DropoffLatitude:     order.DeliveryLatitude,
		DropoffLongitude:    order.DeliveryLongitude,
		Distance:            distance,
		EstimatedDuration:   estimatedDuration,
		DeliveryFee:         order.DeliveryFee,
		Tip:                 order.DriverTip,
		TotalPayout:         order.DeliveryFee + order.DriverTip, // 100% to driver — subscription model
	}

	// Reuse any existing Delivery row for this order (retry-reset / cancelled) — the
	// order_id uniqueIndex forbids a second row (#579).
	if err := services.AssignDeliveryForOrder(tx, &delivery); err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create delivery"})
		return
	}

	// Targeted Updates (not a full-row Save(&order)) so this manual-assign persist
	// can never clobber the payout-hold columns (#460 race 1).
	now := time.Now()
	order.DeliveryID = &delivery.ID
	order.Status = models.OrderStatusPickedUp
	order.PickedUpAt = &now
	order.EstimatedDeliveryTime = estimatedDuration

	if err := tx.Model(&models.Order{}).Where("id = ?", order.ID).Updates(map[string]any{
		"delivery_id":             order.DeliveryID,
		"status":                  order.Status,
		"picked_up_at":            order.PickedUpAt,
		"estimated_delivery_time": order.EstimatedDeliveryTime,
	}).Error; err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update order"})
		return
	}

	// Stage the manual-assign event in the same transaction (outbox).
	if err := services.EnqueueEvent(tx, services.SubjectDeliveryAssigned, "delivery.manual_assigned", partner.UserID, map[string]interface{}{
		"delivery_id": delivery.ID.String(),
		"order_id":    order.ID.String(),
		"partner_id":  partner.ID.String(),
		"assigned_by": userID.String(),
	}); err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to record delivery event"})
		return
	}

	tx.Commit()

	c.JSON(http.StatusOK, gin.H{
		"delivery": delivery.ToResponse(),
		"message":  "Delivery manually assigned",
	})
}

// --- Partner document endpoints ---

// UploadPartnerDocument handles document upload for delivery partner verification
func (h *DeliveryHandler) UploadPartnerDocument(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var partner models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner profile not found"})
		return
	}

	docType := models.PartnerDocType(c.PostForm("type"))
	validTypes := map[models.PartnerDocType]bool{
		models.PartnerDocDrivingLicense:     true,
		models.PartnerDocVehicleRC:          true,
		models.PartnerDocInsurance:          true,
		models.PartnerDocAadhaar:            true,
		models.PartnerDocPanCard:            true,
		models.PartnerDocPhoto:              true,
		models.PartnerDocPoliceVerification: true,
		models.PartnerDocVehicleFront:       true,
		models.PartnerDocVehicleBack:        true,
		models.PartnerDocVehicleLeft:        true,
		models.PartnerDocVehicleRight:       true,
		models.PartnerDocVehicleTop:         true,
		models.PartnerDocVehicleNumberPlate: true,
	}
	if !validTypes[docType] {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid document type"})
		return
	}

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File is required"})
		return
	}
	defer file.Close()

	isPhoto := docType == models.PartnerDocPhoto || models.IsVehiclePhoto(docType)

	// File size limits: 5MB for profile photo, 10MB for documents
	maxSize := int64(10 * 1024 * 1024) // 10MB for documents
	if isPhoto {
		maxSize = 5 * 1024 * 1024 // 5MB for profile photo
	}
	if header.Size > maxSize {
		if isPhoto {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Profile photo too large (max 5MB)"})
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"error": "File too large (max 10MB)"})
		}
		return
	}

	contentType := header.Header.Get("Content-Type")

	// Profile photo: JPEG/PNG only. Documents: JPEG/PNG/WebP/PDF
	if isPhoto {
		photoTypes := map[string]bool{"image/jpeg": true, "image/png": true}
		if !photoTypes[contentType] {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Profile photo must be JPEG or PNG"})
			return
		}
	} else {
		docContentTypes := map[string]bool{
			"image/jpeg":      true,
			"image/png":       true,
			"image/webp":      true,
			"application/pdf": true,
		}
		if !docContentTypes[contentType] {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid file type. Allowed: JPEG, PNG, WebP, PDF"})
			return
		}
	}
	sniffed, err := sniffContentType(file)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Could not read file"})
		return
	}
	if isPhoto {
		photoTypes := map[string]bool{"image/jpeg": true, "image/png": true}
		if !photoTypes[sniffed] {
			c.JSON(http.StatusBadRequest, gin.H{"error": "File contents don't match an allowed photo type"})
			return
		}
	} else {
		docContentTypes := map[string]bool{
			"image/jpeg": true, "image/png": true, "image/webp": true, "application/pdf": true,
		}
		if !docContentTypes[sniffed] {
			c.JSON(http.StatusBadRequest, gin.H{"error": "File contents don't match an allowed document type"})
			return
		}
	}
	contentType = sniffed

	// Upload to storage — photos go to public bucket, verification docs to private
	folder := fmt.Sprintf("delivery-partners/%s/%s", partner.ID, docType)
	var uploadedPath string
	var bucket string

	if docType == models.PartnerDocPhoto {
		bucket = config.AppConfig.GCSPublicBucket
		uploadedPath, err = services.UploadPublicFile(c.Request.Context(), folder, header.Filename, file, contentType)
	} else {
		bucket = config.AppConfig.GCSPrivateBucket
		uploadedPath, err = services.UploadPrivateFile(c.Request.Context(), folder, header.Filename, file, contentType)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to upload file"})
		return
	}

	// Upsert: replace existing doc of same type
	var existingDoc models.DeliveryPartnerDocument
	if err := database.DB.Where("partner_id = ? AND type = ?", partner.ID, docType).First(&existingDoc).Error; err == nil {
		existingDoc.FileName = header.Filename
		existingDoc.FilePath = uploadedPath
		existingDoc.Bucket = bucket
		existingDoc.ContentType = contentType
		existingDoc.FileSize = header.Size
		existingDoc.Status = models.DocStatusPending
		existingDoc.RejectionReason = ""
		database.DB.Save(&existingDoc)
		c.JSON(http.StatusOK, existingDoc.ToResponse())
		return
	}

	doc := models.DeliveryPartnerDocument{
		PartnerID:   partner.ID,
		Type:        docType,
		FileName:    header.Filename,
		FilePath:    uploadedPath,
		Bucket:      bucket,
		ContentType: contentType,
		FileSize:    header.Size,
		Status:      models.DocStatusPending,
	}

	if err := database.DB.Create(&doc).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save document"})
		return
	}

	c.JSON(http.StatusCreated, doc.ToResponse())
}

// GetPartnerDocuments returns the authenticated partner's documents
func (h *DeliveryHandler) GetPartnerDocuments(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var partner models.DeliveryPartner
	if err := database.DB.Where("user_id = ?", userID).First(&partner).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Delivery partner profile not found"})
		return
	}

	var docs []models.DeliveryPartnerDocument
	database.DB.Where("partner_id = ?", partner.ID).Order("created_at DESC").Find(&docs)

	responses := make([]models.PartnerDocumentResponse, len(docs))
	for i, d := range docs {
		responses[i] = d.ToResponse()
	}

	c.JSON(http.StatusOK, gin.H{"data": responses})
}

// --- Zone CRUD endpoints ---

// ListZones returns all delivery zones
func (h *DeliveryHandler) ListZones(c *gin.Context) {
	city := c.Query("city")
	country := c.Query("country")
	tier := c.Query("tier")
	activeOnly := c.DefaultQuery("active", "true")

	query := database.DB.Model(&models.DeliveryZone{})
	if city != "" {
		query = query.Where("city ILIKE ?", "%"+city+"%")
	}
	if country != "" {
		query = query.Where("country = ?", country)
	}
	if tier != "" {
		query = query.Where("tier = ?", tier)
	}
	if activeOnly == "true" {
		query = query.Where("is_active = ?", true)
	}

	var zones []models.DeliveryZone
	if err := query.Order("country, state, city, name").Find(&zones).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch zones"})
		return
	}

	responses := make([]models.DeliveryZoneResponse, len(zones))
	for i, z := range zones {
		responses[i] = z.ToResponse()
	}

	c.JSON(http.StatusOK, gin.H{"data": responses})
}

// CreateZone creates a new delivery zone
func (h *DeliveryHandler) CreateZone(c *gin.Context) {
	var req struct {
		Name                string  `json:"name" binding:"required"`
		City                string  `json:"city" binding:"required"`
		State               string  `json:"state"`
		Country             string  `json:"country"`
		Tier                string  `json:"tier"`
		MinLatitude         float64 `json:"minLatitude"`
		MaxLatitude         float64 `json:"maxLatitude"`
		MinLongitude        float64 `json:"minLongitude"`
		MaxLongitude        float64 `json:"maxLongitude"`
		Boundary            string  `json:"boundary"`
		Currency            string  `json:"currency"`
		BaseFare            float64 `json:"baseFare"`
		PerKmRate           float64 `json:"perKmRate"`
		MinimumFare         float64 `json:"minimumFare"`
		TipEnabled          *bool   `json:"tipEnabled"`
		DefaultTipPercent   float64 `json:"defaultTipPercent"`
		MaxTipAmount        float64 `json:"maxTipAmount"`
		DriverPayoutPercent float64 `json:"driverPayoutPercent"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	country := req.Country
	if country == "" {
		country = "IN"
	}
	currency := req.Currency
	if currency == "" {
		currency = "INR"
	}
	tier := req.Tier
	if tier == "" {
		tier = "standard"
	}
	tipEnabled := true
	if req.TipEnabled != nil {
		tipEnabled = *req.TipEnabled
	}
	defaultTip := req.DefaultTipPercent
	if defaultTip == 0 {
		defaultTip = 10
	}
	driverPayout := req.DriverPayoutPercent
	if driverPayout == 0 {
		driverPayout = 80
	}

	zone := models.DeliveryZone{
		Name:                req.Name,
		City:                req.City,
		State:               req.State,
		Country:             country,
		Tier:                tier,
		MinLatitude:         req.MinLatitude,
		MaxLatitude:         req.MaxLatitude,
		MinLongitude:        req.MinLongitude,
		MaxLongitude:        req.MaxLongitude,
		Boundary:            req.Boundary,
		Currency:            currency,
		BaseFare:            req.BaseFare,
		PerKmRate:           req.PerKmRate,
		MinimumFare:         req.MinimumFare,
		SurgeMultiplier:     1.0,
		TipEnabled:          tipEnabled,
		DefaultTipPercent:   defaultTip,
		MaxTipAmount:        req.MaxTipAmount,
		DriverPayoutPercent: driverPayout,
		IsActive:            true,
	}

	if err := database.DB.Create(&zone).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create zone"})
		return
	}

	c.JSON(http.StatusCreated, zone.ToResponse())
}

// UpdateZone updates a delivery zone
func (h *DeliveryHandler) UpdateZone(c *gin.Context) {
	zoneID := c.Param("id")

	var zone models.DeliveryZone
	if err := database.DB.Where("id = ?", zoneID).First(&zone).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Zone not found"})
		return
	}

	var req struct {
		Name                *string  `json:"name"`
		City                *string  `json:"city"`
		State               *string  `json:"state"`
		Country             *string  `json:"country"`
		Tier                *string  `json:"tier"`
		MinLatitude         *float64 `json:"minLatitude"`
		MaxLatitude         *float64 `json:"maxLatitude"`
		MinLongitude        *float64 `json:"minLongitude"`
		MaxLongitude        *float64 `json:"maxLongitude"`
		Boundary            *string  `json:"boundary"`
		Currency            *string  `json:"currency"`
		BaseFare            *float64 `json:"baseFare"`
		PerKmRate           *float64 `json:"perKmRate"`
		MinimumFare         *float64 `json:"minimumFare"`
		SurgeMultiplier     *float64 `json:"surgeMultiplier"`
		TipEnabled          *bool    `json:"tipEnabled"`
		DefaultTipPercent   *float64 `json:"defaultTipPercent"`
		MaxTipAmount        *float64 `json:"maxTipAmount"`
		DriverPayoutPercent *float64 `json:"driverPayoutPercent"`
		IsActive            *bool    `json:"isActive"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if req.Name != nil {
		zone.Name = *req.Name
	}
	if req.City != nil {
		zone.City = *req.City
	}
	if req.State != nil {
		zone.State = *req.State
	}
	if req.Country != nil {
		zone.Country = *req.Country
	}
	if req.Tier != nil {
		zone.Tier = *req.Tier
	}
	if req.MinLatitude != nil {
		zone.MinLatitude = *req.MinLatitude
	}
	if req.MaxLatitude != nil {
		zone.MaxLatitude = *req.MaxLatitude
	}
	if req.MinLongitude != nil {
		zone.MinLongitude = *req.MinLongitude
	}
	if req.MaxLongitude != nil {
		zone.MaxLongitude = *req.MaxLongitude
	}
	if req.Boundary != nil {
		zone.Boundary = *req.Boundary
	}
	if req.Currency != nil {
		zone.Currency = *req.Currency
	}
	if req.BaseFare != nil {
		zone.BaseFare = *req.BaseFare
	}
	if req.PerKmRate != nil {
		zone.PerKmRate = *req.PerKmRate
	}
	if req.MinimumFare != nil {
		zone.MinimumFare = *req.MinimumFare
	}
	if req.SurgeMultiplier != nil {
		zone.SurgeMultiplier = *req.SurgeMultiplier
	}
	if req.TipEnabled != nil {
		zone.TipEnabled = *req.TipEnabled
	}
	if req.DefaultTipPercent != nil {
		zone.DefaultTipPercent = *req.DefaultTipPercent
	}
	if req.MaxTipAmount != nil {
		zone.MaxTipAmount = *req.MaxTipAmount
	}
	if req.DriverPayoutPercent != nil {
		zone.DriverPayoutPercent = *req.DriverPayoutPercent
	}
	if req.IsActive != nil {
		zone.IsActive = *req.IsActive
	}

	if err := database.DB.Save(&zone).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update zone"})
		return
	}

	c.JSON(http.StatusOK, zone.ToResponse())
}

// DeleteZone soft-deletes a delivery zone
func (h *DeliveryHandler) DeleteZone(c *gin.Context) {
	zoneID := c.Param("id")

	var zone models.DeliveryZone
	if err := database.DB.Where("id = ?", zoneID).First(&zone).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Zone not found"})
		return
	}

	if err := database.DB.Delete(&zone).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete zone"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Zone deleted"})
}

func driverCountryCode(raw string) string {
	country, ok := services.NormalizeKitchenCountry(raw)
	if !ok {
		return "unsupported"
	}
	return country
}

func activeDeliveryResponse(delivery *models.Delivery) gin.H {
	response := deliveryDetailResponse(delivery)
	response["chef"] = gin.H{"name": delivery.Order.Chef.BusinessName, "phone": delivery.Order.Chef.User.Phone}
	response["customer"] = gin.H{"name": strings.TrimSpace(delivery.Order.Customer.FirstName + " " + delivery.Order.Customer.LastName), "phone": delivery.Order.Customer.Phone}
	return response
}
