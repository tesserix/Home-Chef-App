package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
	"gorm.io/gorm"
)

func kitchenAllowed(role, route string) bool {
	if role == "owner" {
		return true
	}
	if role != "chef" {
		return false
	}
	path := strings.TrimPrefix(route, "/api/v1/chef/")
	switch path {
	case "team/activity", "onboarding/status", "orders", "orders/:orderId", "orders/:orderId/status", "orders/:orderId/photos",
		"capacity-settings", "daily-menu", "daily-menu/:date", "weekly-menu", "menu":
		return true
	}
	return strings.HasPrefix(path, "menu/")
}

// KitchenUserID is the profile lookup key only. GetUserID remains the signed-in actor.
func KitchenUserID(c *gin.Context) (uuid.UUID, bool) {
	if id, ok := c.Get("kitchenProfileUser"); ok {
		return id.(uuid.UUID), true
	}
	return GetUserID(c)
}

// KitchenScope verifies each explicit selection, including after revocation.
func KitchenScope() gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, selected := c.GetQuery("kitchenId")
		if !selected {
			c.Next()
			return
		}
		id, err := uuid.Parse(raw)
		actor, ok := GetUserID(c)
		pool, _ := GetAuthPool(c)
		if err != nil || !ok || pool != models.PoolBusiness || len(c.Request.URL.Query()["kitchenId"]) != 1 {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		var row struct {
			UserID     uuid.UUID
			Role       string
			IsVerified bool
		}
		err = database.DB.WithContext(c.Request.Context()).Table("chef_profiles AS p").
			Select("p.user_id, p.is_verified, CASE WHEN p.user_id = ? THEN 'owner' ELSE m.role END AS role", actor).
			Joins("LEFT JOIN kitchen_members m ON m.kitchen_id=p.id AND m.user_id=?", actor).
			Where("p.id=? AND (p.user_id=? OR m.user_id IS NOT NULL)", id, actor).Take(&row).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		path := c.FullPath()
		summary := row.Role == "chef" && path == "/api/v1/chef/profile" && c.Request.Method == http.MethodGet
		if err != nil || (!summary && !kitchenAllowed(row.Role, path)) {
			c.AbortWithStatusJSON(403, gin.H{"error": "Kitchen access unavailable. Check Team & Access."})
			return
		}
		if row.UserID != actor {
			if path == "/api/v1/chef/onboarding/status" {
				status := "pending_review"
				if row.IsVerified {
					status = "verified"
				}
				c.AbortWithStatusJSON(200, gin.H{"status": status, "completed": true, "chefId": id, "kitchenRole": row.Role})
				return
			}
			if !row.IsVerified || strings.Contains(path, "/chef/me/") || strings.Contains(path, "/chef/onboarding") {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
			c.Set("kitchenProfileUser", row.UserID)
		}
		c.Set("selectedKitchenID", id.String())
		c.Set("kitchenRole", row.Role)
		c.Next()
	}
}
