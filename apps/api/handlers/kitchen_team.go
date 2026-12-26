package handlers

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"net/mail"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type KitchenTeam struct {
	Send func(email, name, role, code string) error
}

func SendKitchenInvitation(email, name, role, code string) error {
	label := "chef (orders and menu)"
	if role == "owner" {
		label = "co-owner (full business access, including payouts)"
	}
	return services.GetEmailService().SendRequired(email, "Join a kitchen on Fe3dr", fmt.Sprintf(
		"<p>You have been invited to <strong>%s</strong> as a %s.</p><p>Sign in to the vendor app or <a href=\"%s\">vendor portal</a> with this email address. Open Team &amp; Access and enter this code within 48 hours.</p><p><strong>%s</strong></p><p>Keep this code private. If you did not expect an invitation, ignore this email.</p>",
		html.EscapeString(name), label, html.EscapeString(vendorPortalBaseURL()), code))
}

type kitchenChoice struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Role     string    `json:"role"`
	Primary  bool      `json:"primary"`
	Verified bool      `json:"verified"`
}

type teamPerson struct {
	ID        uuid.UUID  `json:"id"`
	Email     string     `json:"email"`
	Role      string     `json:"role"`
	Primary   bool       `json:"primary"`
	Self      bool       `json:"self"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

func (KitchenTeam) List(c *gin.Context) {
	actor, ok := middleware.GetUserID(c)
	if !ok {
		c.AbortWithStatus(401)
		return
	}
	db := database.DB.WithContext(c.Request.Context())

	choices := []kitchenChoice{}
	err := db.Table("chef_profiles p").
		Select("p.id, p.business_name AS name, p.is_verified AS verified, p.user_id=? AS \"primary\", CASE WHEN p.user_id=? THEN 'owner' ELSE m.role END AS role", actor, actor).
		Joins("LEFT JOIN kitchen_members m ON p.id=m.kitchen_id AND m.user_id=?", actor).
		Where("p.user_id=? OR m.user_id IS NOT NULL", actor).
		Order("p.business_name, p.id").Scan(&choices).Error
	if err != nil {
		c.AbortWithStatus(503)
		return
	}
	for i := range choices {
		if isPlaceholderBusinessName(choices[i].Name) {
			choices[i].Name = "Kitchen in setup"
		}
	}
	members, invites := []teamPerson{}, []teamPerson{}
	for _, k := range choices {
		if k.Role != "owner" || k.ID.String() != c.Query("teamId") {
			continue
		}
		err = db.Raw(`SELECT u.id,u.email,u.id=? AS self,true AS "primary",'owner' AS role FROM users u JOIN chef_profiles p ON p.user_id=u.id WHERE p.id=?
			UNION ALL SELECT u.id,u.email,u.id=? AS self,false,m.role FROM users u JOIN kitchen_members m ON u.id=m.user_id WHERE m.kitchen_id=? ORDER BY email`, actor, k.ID, actor, k.ID).Scan(&members).Error
		if err != nil {
			c.AbortWithStatus(503)
			return
		}
		if err := db.Model(&models.KitchenInvite{}).Select("id,email,role,expires_at").Where("kitchen_id=?", k.ID).Order("email").Scan(&invites).Error; err != nil {
			c.AbortWithStatus(503)
			return
		}
	}
	c.JSON(200, gin.H{"kitchens": choices, "members": members, "invites": invites})
}

type teamCommand struct {
	Action    string    `json:"action"`
	KitchenID uuid.UUID `json:"kitchenId"`
	Target    uuid.UUID `json:"target"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	Code      string    `json:"code"`
}

type teamError struct {
	status  int
	message string
}

func (e teamError) Error() string { return e.message }

var teamDenied = teamError{403, "Access denied or invitation invalid. Check your account and code."}
var teamMissing = teamError{404, "This team entry no longer exists. Refresh and try again."}

func teamDigest(code string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(code))) }

func (h KitchenTeam) Change(c *gin.Context) {
	actor, ok := middleware.GetUserID(c)
	if !ok {
		c.AbortWithStatus(401)
		return
	}
	var req teamCommand
	if c.ShouldBindJSON(&req) != nil {
		c.AbortWithStatus(400)
		return
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.Code = strings.TrimSpace(req.Code)
	if (req.Action == "invite" || req.Action == "role") && req.Role != "chef" && req.Role != "owner" {
		c.AbortWithStatusJSON(400, gin.H{"error": "Choose chef or co-owner."})
		return
	}
	db := database.DB.WithContext(c.Request.Context())

	if req.Action == "start" {
		profile, err := getOrCreateChefProfile(actor)
		if err != nil {
			c.AbortWithStatus(503)
			return
		}
		c.JSON(200, gin.H{"kitchenId": profile.ID})
		return
	}
	var name, code string
	err := db.Transaction(func(tx *gorm.DB) error {
		if req.Action == "accept" {
			var inv models.KitchenInvite
			if err := tx.Where("digest=? AND expires_at>now()", teamDigest(req.Code)).Take(&inv).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return teamDenied
				}
				return err
			}
			req.KitchenID = inv.KitchenID
		}
		// Serialize all changes, including concurrent owner departures and invitation redemption.
		var p models.ChefProfile
		if err := tx.Select("id", "user_id", "business_name", "is_verified").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", req.KitchenID).Take(&p).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return teamDenied
			}
			return err
		}
		name = p.BusinessName
		if isPlaceholderBusinessName(name) {
			name = "Kitchen in setup"
		}
		var self models.User
		if err := tx.Select("email").Where("id=? AND auth_pool='business' AND is_active", actor).Take(&self).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return teamDenied
			}
			return err
		}
		var member models.KitchenMember
		err := tx.Where("kitchen_id=? AND user_id=?", p.ID, actor).Take(&member).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		owner := actor == p.UserID || member.Role == "owner"
		if !owner && req.Action != "accept" && (req.Action != "leave" || member.UserID != actor) {
			return teamDenied
		}
		switch req.Action {
		case "accept":
			var inv models.KitchenInvite
			if err := tx.Where("kitchen_id=? AND digest=? AND email=? AND expires_at>now()", p.ID, teamDigest(req.Code), strings.ToLower(self.Email)).Take(&inv).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return teamDenied
				}
				return err
			}
			if owner || member.UserID == actor {
				return teamError{409, "You already belong to this kitchen."}
			}
			req.Role, req.Target = inv.Role, actor
			if err := tx.Create(&models.KitchenMember{KitchenID: p.ID, UserID: actor, Role: inv.Role}).Error; err != nil {
				return err
			}
			if err := tx.Delete(&inv).Error; err != nil {
				return err
			}
		case "invite", "resend":
			var inv models.KitchenInvite
			if req.Action == "resend" {
				if err := tx.Where("id=? AND kitchen_id=?", req.Target, p.ID).Take(&inv).Error; err != nil {
					if errors.Is(err, gorm.ErrRecordNotFound) {
						return teamMissing
					}
					return err
				}
				req.Role, req.Email = inv.Role, inv.Email
			} else {
				address, err := mail.ParseAddress(req.Email)
				if err != nil || address.Address != req.Email || len(req.Email) > 254 {
					return teamError{400, "Enter a valid email address."}
				}
				var n int64
				if err := tx.Model(&models.KitchenInvite{}).Where("kitchen_id=? AND email=?", p.ID, req.Email).Count(&n).Error; err != nil {
					return err
				}
				if n > 0 {
					return teamError{409, "Invitation already exists. Use Resend."}
				}
				inv.ID = uuid.New()
				inv.KitchenID, inv.Email, inv.Role = p.ID, req.Email, req.Role
			}
			var existing int64
			if err := tx.Model(&models.User{}).Where("lower(email)=? AND (id=? OR id IN (SELECT user_id FROM kitchen_members WHERE kitchen_id=?))", req.Email, p.UserID, p.ID).Count(&existing).Error; err != nil {
				return err
			}
			if existing > 0 {
				return teamError{409, "This person already belongs to the kitchen."}
			}
			code = strings.ReplaceAll(uuid.NewString(), "-", "")
			inv.Digest, inv.Inviter, inv.ExpiresAt = teamDigest(code), actor, time.Now().Add(48*time.Hour)
			req.Target = inv.ID
			if err := tx.Save(&inv).Error; err != nil {
				return err
			}
		case "revoke":
			result := tx.Where("id=? AND kitchen_id=?", req.Target, p.ID).Delete(&models.KitchenInvite{})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected == 0 {
				return teamMissing
			}
		case "role", "remove", "leave":
			if req.Action == "leave" {
				req.Target = actor
			}
			if err := changeKitchenMember(tx, p, req); err != nil {
				return err
			}
		default:
			return teamError{400, "Unknown team action."}
		}
		// Count the resulting team under the kitchen lock. Acceptance replaces a
		// reservation and resending extends one, so neither consumes two places.
		if req.Role == "owner" && (req.Action == "invite" || req.Action == "resend" || req.Action == "accept" || req.Action == "role") {
			var places int64
			if err := tx.Raw(`SELECT
				(SELECT count(*) FROM kitchen_members WHERE kitchen_id=? AND role='owner') +
				(SELECT count(*) FROM kitchen_invites WHERE kitchen_id=? AND role='owner' AND expires_at>now())`, p.ID, p.ID).Scan(&places).Error; err != nil {
				return err
			}
			if places > 5 {
				return teamError{409, "All five co-owner places are taken. Revoke an invitation or remove a co-owner first."}
			}
		}
		return tx.Create(&models.KitchenEvent{ID: uuid.New(), KitchenID: p.ID, Actor: actor, Target: req.Target, Action: req.Action, Role: req.Role}).Error
	})
	if err != nil {
		var problem teamError
		if errors.As(err, &problem) {
			c.JSON(problem.status, gin.H{"error": problem.message})
			return
		}
		c.JSON(503, gin.H{"error": "Team update unavailable. Refresh before retrying."})
		return
	}
	if code != "" && (h.Send == nil || h.Send(req.Email, name, req.Role, code) != nil) {
		c.JSON(502, gin.H{"error": "Invitation saved but email delivery failed. Use Resend."})
		return
	}
	c.JSON(200, gin.H{"kitchenId": req.KitchenID})
}

func changeKitchenMember(tx *gorm.DB, p models.ChefProfile, req teamCommand) error {
	if req.Target == p.UserID {
		if req.Action == "role" && req.Role == "owner" {
			return nil
		}
		var next models.KitchenMember
		err := tx.Table("kitchen_members m").Select("m.*").Joins("JOIN users u ON u.id=m.user_id AND u.auth_pool='business' AND u.is_active AND u.deleted_at IS NULL").
			Where("m.kitchen_id=? AND m.role='owner' AND NOT EXISTS (SELECT 1 FROM chef_profiles WHERE user_id=m.user_id)", p.ID).
			Order("m.created_at,m.user_id").Take(&next).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return teamError{409, "First add an active co-owner without another primary kitchen."}
		}
		if err != nil {
			return err
		}
		if err := tx.Delete(&next).Error; err != nil {
			return err
		}
		if err := tx.Table("chef_profiles").Where("id=?", p.ID).Update("user_id", next.UserID).Error; err != nil {
			return err
		}
		if p.IsVerified {
			// The successor must also pass the default (no kitchen selection) login gate.
			result := tx.Table("users").
				Where("id=? AND auth_pool=? AND role IN ? AND is_active AND deleted_at IS NULL", next.UserID, models.PoolBusiness, []models.UserRole{models.RoleChef, models.RoleCustomer}).
				Update("role", models.RoleChef)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return teamError{409, "Choose an active business owner before leaving."}
			}
		}
		if req.Action == "role" {
			if err := tx.Create(&models.KitchenMember{KitchenID: p.ID, UserID: req.Target, Role: "chef"}).Error; err != nil {
				return err
			}
		}
	} else {
		row := tx.Where("kitchen_id=? AND user_id=?", p.ID, req.Target)
		var result *gorm.DB
		if req.Action == "role" {
			result = row.Model(&models.KitchenMember{}).Update("role", req.Role)
		} else {
			result = row.Delete(&models.KitchenMember{})
		}
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return teamMissing
		}
	}
	if req.Action != "role" || req.Role != "owner" {
		return tx.Where("kitchen_id=? AND inviter=?", p.ID, req.Target).Delete(&models.KitchenInvite{}).Error
	}
	return nil
}

// Activity counts only orders visible in the selected kitchen's current mode.
func (KitchenTeam) Activity(c *gin.Context) {
	id, err := uuid.Parse(c.GetString("selectedKitchenID"))
	if err != nil {
		c.AbortWithStatus(400)
		return
	}
	var pending int64
	if err := chefVisibleOrders(id).WithContext(c.Request.Context()).
		Where("status = ?", models.OrderStatusPending).Count(&pending).Error; err != nil {
		c.AbortWithStatus(503)
		return
	}
	c.JSON(200, gin.H{"pending": pending, "role": c.GetString("kitchenRole")})
}
