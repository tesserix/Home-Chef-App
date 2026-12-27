package handlers

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Manual submission requires the signed-in owner and verified kitchen.
func SubmitDocketItem(c *gin.Context) {
	uid, ok := docketOwner(c)
	if !ok {
		return
	}
	var req struct {
		ID       uuid.UUID    `json:"id"`
		Revision int64        `json:"revision"`
		Slot     *int         `json:"slot"`
		Review   *PriceReview `json:"review"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if c.ShouldBindJSON(&req) != nil || req.Slot == nil || *req.Slot < 0 {
		c.Status(400)
		return
	}
	ctx := c.Request.Context()
	db := database.DB.WithContext(ctx)
	var chef models.ChefProfile
	var d vendorDocket
	if db.Where("user_id = ? AND is_verified", uid).First(&chef).Error != nil || chef.IsTestMode() ||
		db.Where("user_id = ? AND revision = ? AND state = 'finished'", uid, req.Revision).First(&d).Error != nil ||
		req.ID != d.ID || *req.Slot >= len(d.Plan.Items) || d.Plan.Items[*req.Slot].Submitted {
		c.Status(409)
		return
	}
	if !strings.EqualFold(services.CurrencyForCountry(chef.PayoutCountry), d.Plan.Currency) {
		c.Status(412)
		return
	}
	i := &d.Plan.Items[*req.Slot]
	if !validReview(chef, i.Price, req.Review) {
		c.Status(422)
		return
	}
	review, ok := checkPrice(c, chef, i.Price, req.Review)
	if !ok {
		return
	}
	if err := submitReviewedDish(ctx, db, &d, chef, *req.Slot, review); err != nil {
		c.Status(409)
		return
	}
	c.JSON(201, d)
}

// Shared by the signed-in owner and the delegated workflow. The latter
// cannot supply a premium-price acknowledgement or modify the plan.
func submitReviewedDish(ctx context.Context, db *gorm.DB, d *vendorDocket, chef models.ChefProfile, slot int, review gin.H) error {
	uid, revision := d.UserID, d.Revision
	previous := d.GrantID
	i := &d.Plan.Items[slot]
	delegated := d.State == "delegated"
	if delegated && (!d.authorized(menuScope, time.Now()) || !validReview(chef, i.Price, nil)) {
		return errDocket
	}
	item := models.MenuItem{
		ID: uuid.New(), ChefID: chef.ID, Name: i.Name, Description: i.Description,
		Price: i.Price, PortionSize: i.Size, Serves: i.Serves, IsAvailable: true,
		AvailableDays: sanitizeWeekdays(i.Days), AvailableDates: i.Dates,
		DietaryTags: ensureStringArray(nil), Ingredients: ensureStringArray(nil), Allergens: ensureStringArray(nil),
	}
	folder := fmt.Sprintf("chefs/%s/menu/%s", chef.ID, item.ID)
	var images []models.MenuItemImage
	committed := false
	defer func() {
		if !committed {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			for _, img := range images {
				if err := services.DeleteAssetURL(cleanup, folder, img.URL); err != nil {
					log.Print("docket: unused menu image cleanup failed")
				}
			}
		}
	}()
	for n, id := range i.Photos {
		var photo docketPhoto
		if db.Where("id = ? AND docket_id IN (?)", id, db.Model(&vendorDocket{}).Select("id").Where("id = ? AND revision = ? AND (expires_at IS NULL OR expires_at > now())", d.ID, revision)).First(&photo).Error != nil {
			return errDocket
		}
		link, err := services.UploadPublicFile(ctx, folder, "dish.jpg", bytes.NewReader(photo.JPEG), "image/jpeg")
		if err != nil {
			return errDocket
		}
		if n == 0 {
			item.ImageURL = link
		}
		images = append(images, models.MenuItemImage{MenuItemID: item.ID, URL: link, SortOrder: n, IsPrimary: n == 0})
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		var locked models.ChefProfile
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&locked, "id = ? AND user_id = ? AND is_verified", chef.ID, uid).Error; err != nil {
			return err
		}
		if (delegated && !locked.IsActive) || locked.IsTestMode() || locked.PayoutCountry != chef.PayoutCountry || priceGuide(locked) != priceGuide(chef) {
			return errDocket
		}
		active, err := d.ownerActive(tx)
		if err != nil || !active || (delegated && !d.authorized(menuScope, time.Now())) {
			return errDocket
		}
		i.Submitted = true
		d.Revision++
		if delegated {
			now := time.Now()
			d.NextAt, d.Attempts = &now, 0
			if d.nextEligible(locked) < 0 {
				d.stop()
				if err := notifyDocket(tx, *d, d.submissionSummary()); err != nil {
					return err
				}
			}
		}
		if err := d.persist(tx, revision, previous, "completed"); err != nil {
			return err
		}
		var approval models.ApprovalRequest
		if err := createMenuApproval(tx, &chef, uid, &item, review, &approval); err != nil {
			return err
		}
		if err := tx.Create(&images).Error; err != nil {
			return err
		}
		return services.EnqueueEvent(tx, services.SubjectApprovalCreated, "approval.created", uid, map[string]any{
			"approval_id": approval.ID.String(), "type": string(approval.Type),
			"chef_id": chef.ID.String(), "title": approval.Title,
		})
	})
	if err != nil {
		return err
	}
	committed = true
	return nil
}
