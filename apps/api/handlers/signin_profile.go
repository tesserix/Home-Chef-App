package handlers

import (
	"github.com/gin-gonic/gin"
	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"gorm.io/gorm"
	"net/http"
)

// The BFF checks email_verified before issuing a Cognito session. Only the
// matching linked address in this application pool can satisfy onboarding.
func verifiedSignIn(db *gorm.DB, u models.User, email string) bool {
	email = services.NormalizeEmail(email)
	if u.AuthPool == "" || email != services.NormalizeEmail(u.Email) || !services.IsValidEmailFormat(email) {
		return false
	}
	var count int64
	return db.Model(&models.UserIdentity{}).Where("user_id = ? AND provider = ? AND email = ?", u.ID, "cognito:"+string(u.AuthPool), email).Count(&count).Error == nil && count > 0
}

func SignInProfile(c *gin.Context) {
	id, ok := middleware.GetUserID(c)
	var u models.User
	db := database.DB.WithContext(c.Request.Context())
	if !ok || db.First(&u, "id = ?", id).Error != nil {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"userId": u.ID, "email": u.Email, "emailVerified": verifiedSignIn(db, u, u.Email), "firstName": u.FirstName, "lastName": u.LastName, "phone": u.Phone, "avatar": u.Avatar})
}
