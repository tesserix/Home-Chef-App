package handlers

import (
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/homechef/api/internal/markets"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"github.com/lib/pq"
)

type PreferenceHandler struct{}

func NewPreferenceHandler() *PreferenceHandler {
	return &PreferenceHandler{}
}

// GetPreferenceOptions returns all active preference options grouped by category.
func (h *PreferenceHandler) GetPreferenceOptions(c *gin.Context) {
	category := c.Query("category")

	var options []models.PreferenceOption
	query := database.DB.Where("is_active = ?", true).Order("category, sort_order")
	if category != "" {
		query = query.Where("category = ?", category)
	}
	query.Find(&options)

	// Group by category
	grouped := map[string][]models.PreferenceOption{}
	for _, opt := range options {
		grouped[opt.Category] = append(grouped[opt.Category], opt)
	}

	c.JSON(http.StatusOK, grouped)
}

type CustomerHandler struct{}

func NewCustomerHandler() *CustomerHandler {
	return &CustomerHandler{}
}

// GetCustomerProfile returns the full customer profile, lazy-creating a CustomerProfile row if needed.
func (h *CustomerHandler) GetCustomerProfile(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var user models.User
	if err := database.DB.First(&user, "id = ?", userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		return
	}

	var profile models.CustomerProfile
	result := database.DB.Where("user_id = ?", userID).First(&profile)
	if result.Error != nil {
		// Lazy-create
		profile = models.CustomerProfile{
			UserID: userID,
		}
		if err := database.DB.Create(&profile).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create customer profile"})
			return
		}
	}

	c.JSON(http.StatusOK, profile.ToResponse(&user))
}

// UpdateCustomerProfile updates user + customer profile fields.
func (h *CustomerHandler) UpdateCustomerProfile(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var req struct {
		FirstName          *string  `json:"firstName"`
		LastName           *string  `json:"lastName"`
		Phone              *string  `json:"phone"`
		PhoneCountry       string   `json:"phoneCountry"`
		DateOfBirth        *string  `json:"dateOfBirth"`
		DietaryPreferences []string `json:"dietaryPreferences"`
		FoodAllergies      []string `json:"foodAllergies"`
		CuisinePreferences []string `json:"cuisinePreferences"`
		SpiceTolerance     *string  `json:"spiceTolerance"`
		HouseholdSize      *string  `json:"householdSize"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	var user models.User
	if err := database.DB.First(&user, "id = ?", userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		return
	}

	// Update user fields
	userUpdates := map[string]interface{}{}
	if req.FirstName != nil {
		userUpdates["first_name"] = *req.FirstName
		user.FirstName = *req.FirstName
	}
	if req.LastName != nil {
		userUpdates["last_name"] = *req.LastName
		user.LastName = *req.LastName
	}
	if req.Phone != nil {
		if *req.Phone != "" {
			country, ok := req.PhoneCountry, true
			if country == "" {
				country = services.DefaultAddressPhoneCountry(database.DB, userID)
			} else {
				country, ok = services.NormalizeKitchenCountry(country)
			}
			if !ok || !services.IsValidPhone(country, *req.Phone) {
				c.JSON(http.StatusBadRequest, gin.H{"error": services.InvalidPhoneMessage(country), "field": "phone"})
				return
			}
		}
		userUpdates["phone"] = *req.Phone
		user.Phone = *req.Phone
	}
	if len(userUpdates) > 0 {
		// Map-based Updates skips the User BeforeSave hook, so mirror the PII
		// columns into their companions here (#710 P1).
		plain := map[string]string{}
		for _, col := range []string{"first_name", "last_name", "phone"} {
			if v, ok := userUpdates[col].(string); ok {
				plain[col] = v
			}
		}
		for k, v := range models.PIIUpdates(plain) {
			userUpdates[k] = v
		}
		database.DB.Model(&user).Updates(userUpdates)
	}

	// Get or create customer profile
	var profile models.CustomerProfile
	result := database.DB.Where("user_id = ?", userID).First(&profile)
	if result.Error != nil {
		profile = models.CustomerProfile{UserID: userID}
		database.DB.Create(&profile)
	}

	// Update profile fields
	profileUpdates := map[string]interface{}{}
	if req.DateOfBirth != nil {
		if *req.DateOfBirth == "" {
			profileUpdates["date_of_birth"] = nil
			profile.DateOfBirth = nil
		} else {
			t, err := time.Parse("2006-01-02", *req.DateOfBirth)
			if err == nil {
				profileUpdates["date_of_birth"] = t
				profile.DateOfBirth = &t
			}
		}
	}
	if req.DietaryPreferences != nil {
		profileUpdates["dietary_preferences"] = pq.StringArray(req.DietaryPreferences)
		profile.DietaryPreferences = req.DietaryPreferences
	}
	if req.FoodAllergies != nil {
		profileUpdates["food_allergies"] = pq.StringArray(req.FoodAllergies)
		profile.FoodAllergies = req.FoodAllergies
	}
	if req.CuisinePreferences != nil {
		profileUpdates["cuisine_preferences"] = pq.StringArray(req.CuisinePreferences)
		profile.CuisinePreferences = req.CuisinePreferences
	}
	if req.SpiceTolerance != nil {
		profileUpdates["spice_tolerance"] = *req.SpiceTolerance
		profile.SpiceTolerance = *req.SpiceTolerance
	}
	if req.HouseholdSize != nil {
		profileUpdates["household_size"] = *req.HouseholdSize
		profile.HouseholdSize = *req.HouseholdSize
	}
	if len(profileUpdates) > 0 {
		database.DB.Model(&profile).Updates(profileUpdates)
	}

	c.JSON(http.StatusOK, profile.ToResponse(&user))
}

// GetOnboardingStatus returns lightweight onboarding status.
func (h *CustomerHandler) GetOnboardingStatus(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	var profile models.CustomerProfile
	c.Header("Cache-Control", "private, no-store")
	result := database.DB.WithContext(c.Request.Context()).Where("user_id = ?", userID).First(&profile)
	if result.Error != nil {
		if !errors.Is(result.Error, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Unable to check onboarding status"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"onboardingCompleted": false,
			"onboardingStep":      0,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"onboardingCompleted": profile.OnboardingCompleted,
		"onboardingStep":      profile.OnboardingStep,
	})
}

// CompleteOnboarding saves profile data and marks onboarding as complete.
func (h *CustomerHandler) CompleteOnboarding(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	if !EnsureLoginEmailVerified(c, userID) {
		return
	}

	var req struct {
		FirstName          string   `json:"firstName"`
		LastName           string   `json:"lastName"`
		Phone              string   `json:"phone"`
		PhoneCountry       string   `json:"phoneCountry"`
		DateOfBirth        string   `json:"dateOfBirth"`
		DietaryPreferences []string `json:"dietaryPreferences"`
		FoodAllergies      []string `json:"foodAllergies"`
		CuisinePreferences []string `json:"cuisinePreferences"`
		SpiceTolerance     string   `json:"spiceTolerance"`
		HouseholdSize      string   `json:"householdSize"`
		// Address fields
		AddressLabel      string  `json:"addressLabel"`
		AddressLine1      string  `json:"addressLine1"`
		AddressLine2      string  `json:"addressLine2"`
		AddressCity       string  `json:"addressCity"`
		AddressState      string  `json:"addressState"`
		AddressPostalCode string  `json:"addressPostalCode"`
		AddressCountry    string  `json:"addressCountry"`
		AddressLatitude   float64 `json:"addressLatitude"`
		AddressLongitude  float64 `json:"addressLongitude"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	var user models.User
	if err := database.DB.First(&user, "id = ?", userID).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "User not found"})
		return
	}

	// Update user fields if provided
	userUpdates := map[string]interface{}{}
	if req.FirstName != "" {
		userUpdates["first_name"] = req.FirstName
	}
	if req.LastName != "" {
		userUpdates["last_name"] = req.LastName
	}
	if req.Phone != "" {
		country, ok := services.CustomerPhoneCountry(req.PhoneCountry, req.AddressCountry)
		if !ok || !services.IsValidPhone(country, req.Phone) {
			c.JSON(http.StatusBadRequest, gin.H{"error": services.InvalidPhoneMessage(country), "field": "phone"})
			return
		}
		userUpdates["phone"] = req.Phone
	}
	if len(userUpdates) > 0 {
		// Map-based Updates skips the User BeforeSave hook, so mirror the PII
		// columns into their companions here (#710 P1).
		plain := map[string]string{}
		for _, col := range []string{"first_name", "last_name", "phone"} {
			if v, ok := userUpdates[col].(string); ok {
				plain[col] = v
			}
		}
		for k, v := range models.PIIUpdates(plain) {
			userUpdates[k] = v
		}
	}

	// Update profile
	profileUpdates := map[string]interface{}{
		"onboarding_completed": true,
		"onboarding_step":      3,
	}
	if req.DateOfBirth != "" {
		if t, err := time.Parse("2006-01-02", req.DateOfBirth); err == nil {
			profileUpdates["date_of_birth"] = t
		}
	}
	if req.DietaryPreferences != nil {
		profileUpdates["dietary_preferences"] = pq.StringArray(req.DietaryPreferences)
	}
	if req.FoodAllergies != nil {
		profileUpdates["food_allergies"] = pq.StringArray(req.FoodAllergies)
	}
	if req.CuisinePreferences != nil {
		profileUpdates["cuisine_preferences"] = pq.StringArray(req.CuisinePreferences)
	}
	if req.SpiceTolerance != "" {
		profileUpdates["spice_tolerance"] = req.SpiceTolerance
	}
	if req.HouseholdSize != "" {
		profileUpdates["household_size"] = req.HouseholdSize
	}
	var address *models.Address
	if strings.TrimSpace(req.AddressLine1) != "" {
		raw := req.AddressCountry
		if raw == "" {
			raw = req.PhoneCountry
		}
		country, ok := services.NormalizeKitchenCountry(raw)
		if !ok || !services.IsValidPostcode(country, req.AddressPostalCode) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Check your delivery country and postcode", "field": "addressPostalCode"})
			return
		}
		market, _ := markets.Lookup(country)
		profileUpdates["preferred_currency"] = market.Currency
		label := strings.TrimSpace(req.AddressLabel)
		if label == "" {
			label = "Home"
		}
		address = &models.Address{UserID: userID, Label: label, Line1: strings.TrimSpace(req.AddressLine1), Line2: req.AddressLine2, City: req.AddressCity, State: req.AddressState, PostalCode: req.AddressPostalCode, Country: country, Latitude: req.AddressLatitude, Longitude: req.AddressLongitude, IsDefault: true}
	}
	// Serialize completions for the same customer, including retries after a lost response.
	err := database.DB.WithContext(c.Request.Context()).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(&models.User{}, "id = ?", userID).Error; err != nil {
			return err
		}
		if len(userUpdates) > 0 {
			if err := tx.Model(&user).Updates(userUpdates).Error; err != nil {
				return err
			}
		}
		var profile models.CustomerProfile
		if err := tx.Where("user_id = ?", userID).First(&profile).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			profile = models.CustomerProfile{ID: uuid.New(), UserID: userID}
			if err := tx.Create(&profile).Error; err != nil {
				return err
			}
		}
		if address != nil {
			if err := saveOnboardingAddress(tx, address); err != nil {
				return err
			}
		}
		return tx.Model(&profile).Updates(profileUpdates).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Could not save your setup. Please try again."})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Onboarding completed", "onboardingCompleted": true, "address": address})
}

func saveOnboardingAddress(tx *gorm.DB, address *models.Address) error {
	var existing models.Address
	err := tx.Where("user_id = ? AND is_default = ?", address.UserID, true).First(&existing).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if err == nil {
		if existing.Line1 == address.Line1 && existing.Line2 == address.Line2 && existing.City == address.City && existing.State == address.State && existing.PostalCode == address.PostalCode && existing.Country == address.Country && existing.Label == address.Label {
			*address = existing
			return nil
		}
		if err := tx.Model(&existing).Update("is_default", false).Error; err != nil {
			return err
		}
	}
	return tx.Create(address).Error
}

// SkipOnboarding marks onboarding as complete without saving data.
// POST /customer/onboarding/skip — no request body required
func (h *CustomerHandler) SkipOnboarding(c *gin.Context) {
	userID, exists := middleware.GetUserID(c)
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
		return
	}

	var profile models.CustomerProfile
	result := database.DB.Where("user_id = ?", userID).First(&profile)
	if result.Error != nil {
		profile = models.CustomerProfile{
			UserID:              userID,
			OnboardingCompleted: true,
			OnboardingStep:      3,
		}
		if err := database.DB.Create(&profile).Error; err != nil {
			log.Print("Failed to create customer profile on skip")
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to skip onboarding"})
			return
		}
	} else {
		database.DB.Model(&profile).Updates(map[string]interface{}{
			"onboarding_completed": true,
			"onboarding_step":      3,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"message":             "Onboarding skipped",
		"onboardingCompleted": true,
	})
}

// UploadAvatar handles customer profile picture uploads.
// POST /customer/avatar — multipart/form-data with field: file
func (h *CustomerHandler) UploadAvatar(c *gin.Context) {
	userID, _ := middleware.GetUserID(c)

	file, header, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File is required"})
		return
	}
	defer file.Close()

	if header.Size > 5*1024*1024 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File too large. Maximum 5 MB."})
		return
	}

	contentType := header.Header.Get("Content-Type")
	if !services.IsImageContentType(contentType) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid file type. Allowed: JPEG, PNG, WebP."})
		return
	}
	sniffed, err := sniffContentType(file)
	if err != nil || !services.IsImageContentType(sniffed) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "File contents don't match an allowed image type."})
		return
	}
	contentType = sniffed

	folder := fmt.Sprintf("customers/%s/avatar", userID.String())
	if _, ok := inspectUpload(c, file); !ok {
		return
	}
	fileURL, err := services.UploadPublicFile(c.Request.Context(), folder, header.Filename, file, contentType)
	if err != nil {
		log.Print("Failed to upload customer avatar")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to upload file"})
		return
	}

	database.DB.Model(&models.User{}).Where("id = ?", userID).Update("avatar", fileURL)

	c.JSON(http.StatusOK, gin.H{"url": fileURL})
}
