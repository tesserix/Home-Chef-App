package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
)

type reviewProfile struct {
	BusinessName string `json:"businessName"`
	Description  string `json:"description"`
	AddressLine1 string `json:"addressLine1"`
	AddressLine2 string `json:"addressLine2"`
	City         string `json:"city"`
	State        string `json:"state"`
	PostalCode   string `json:"postalCode"`
}

func (p *reviewProfile) valid() bool {
	for _, f := range []struct {
		value    *string
		min, max int
	}{
		{&p.BusinessName, 3, 120}, {&p.Description, 50, 500},
		{&p.AddressLine1, 3, 250}, {&p.AddressLine2, 0, 250},
		{&p.City, 2, 100}, {&p.State, 2, 100}, {&p.PostalCode, 4, 6},
	} {
		*f.value = strings.TrimSpace(*f.value)
		if n := utf8.RuneCountInString(*f.value); n < f.min || n > f.max {
			return false
		}
	}
	return !isPlaceholderBusinessName(p.BusinessName)
}

// UpdateReviewProfile edits the original submission without renewing its deadline
// or granting dashboard permissions. Team membership alone is insufficient.
func (h *UploadHandler) UpdateReviewProfile(c *gin.Context) {
	actor, ok := middleware.GetUserID(c)
	if !ok || actor == uuid.Nil {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	var p reviewProfile
	if c.ShouldBindJSON(&p) != nil || !p.valid() {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Check the kitchen name, 50–500 character description and address."})
		return
	}
	conflict := errors.New("This application is no longer editable. Refresh its status.")
	invalid := errors.New("Check the state or region and postcode for your kitchen country.")
	taken := errors.New("This kitchen name is already taken.")
	err := database.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		var chef models.ChefProfile
		lock := clause.Locking{Strength: "UPDATE"}
		if err := tx.Clauses(lock).Where("user_id = ? AND is_verified = ?", actor, false).First(&chef).Error; err != nil {
			return err
		}
		var review models.ApprovalRequest
		if err := tx.Clauses(lock).Where("chef_id = ? AND type = ?", chef.ID, models.ApprovalKitchenOnboarding).
			Order("created_at DESC").First(&review).Error; err != nil {
			return err
		}
		if review.Status != models.ApprovalPending || review.SubmittedByID != actor {
			return conflict
		}
		country, ok := services.NormalizeKitchenCountry(chef.PayoutCountry)
		if !ok || !services.IsValidPostcode(country, p.PostalCode) {
			return invalid
		}
		if p.State != chef.State {
			zone, err := services.ResolveMarketTimezone(tx, country, p.State)
			if err != nil {
				return invalid
			}
			chef.Timezone = zone
		}
		if chef.BusinessName != p.BusinessName {
			var count int64
			if err := tx.Model(&models.ChefProfile{}).Where("business_name = ?", p.BusinessName).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return taken
			}
			chef.Slug = models.ChefSlug(p.BusinessName)
		}
		if chef.AddressLine1 != p.AddressLine1 || chef.AddressLine2 != p.AddressLine2 ||
			chef.City != p.City || chef.State != p.State || chef.PostalCode != p.PostalCode {
			chef.Latitude, chef.Longitude = 0, 0
		}
		chef.BusinessName, chef.Description = p.BusinessName, p.Description
		chef.AddressLine1, chef.AddressLine2 = p.AddressLine1, p.AddressLine2
		chef.City, chef.State, chef.PostalCode = p.City, p.State, p.PostalCode
		if err := tx.Model(&chef).Select("BusinessName", "Slug", "Description", "AddressLine1", "AddressLine2",
			"AddressLine1Enc", "AddressLine2Enc", "City", "State", "PostalCode", "Timezone", "Latitude", "Longitude").
			Updates(&chef).Error; err != nil {
			return err
		}
		snapshot := map[string]any{}
		if review.SubmittedData != "" {
			if err := json.Unmarshal([]byte(review.SubmittedData), &snapshot); err != nil || snapshot == nil {
				return conflict
			}
		}
		snapshot["businessName"], snapshot["city"] = p.BusinessName, p.City
		payload, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		return tx.Model(&review).Updates(map[string]any{
			"title": "Kitchen Onboarding: " + p.BusinessName, "submitted_data": string(payload),
		}).Error
	})
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound), errors.Is(err, conflict):
		c.JSON(http.StatusConflict, gin.H{"error": conflict.Error()})
	case errors.Is(err, invalid):
		c.JSON(http.StatusBadRequest, gin.H{"error": invalid.Error()})
	case errors.Is(err, taken), errors.Is(err, gorm.ErrDuplicatedKey):
		c.JSON(http.StatusConflict, gin.H{"error": taken.Error()})
	case err != nil:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not save your changes. Please retry."})
	default:
		c.JSON(http.StatusOK, p)
	}
}
