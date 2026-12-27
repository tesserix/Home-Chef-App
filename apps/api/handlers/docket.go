package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/jpeg"
	"io"
	"math"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type docketItem struct {
	Name        string      `json:"name"`
	Price       float64     `json:"price"`
	Size        string      `json:"size"`
	Serves      int         `json:"serves"`
	Days        []int       `json:"days"`
	Dates       []string    `json:"dates"`
	Photos      []uuid.UUID `json:"photos"`
	Description string      `json:"description"`
	Submitted   bool        `json:"submitted"`
}

type docketPlan struct {
	Currency    string       `json:"currency"`
	Kitchen     string       `json:"kitchen"`
	Open        string       `json:"open"`
	Close       string       `json:"close"`
	Weekdays    []int        `json:"weekdays"`
	Items       []docketItem `json:"items"`
	Notes       string       `json:"notes"`
	Description string       `json:"description"`
	Step        int          `json:"step"`
}

type vendorDocket struct {
	GrantID   *uuid.UUID `json:"grantId,omitempty"`
	Scope     string     `json:"scope,omitempty"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	ID        uuid.UUID  `json:"id"`
	UserID    uuid.UUID  `json:"-"`
	Revision  int64      `json:"revision"`
	State     string     `json:"state"`
	Plan      docketPlan `gorm:"serializer:json;type:jsonb" json:"plan"`
	NextAt    *time.Time `json:"-"`
	Attempts  int        `json:"-"`
	UpdatedAt time.Time  `json:"-"`
}

type docketPhoto struct {
	ID       uuid.UUID
	DocketID uuid.UUID
	JPEG     []byte `gorm:"column:jpeg"`
}

var errDocket = errors.New("invalid docket transition")

func (i docketItem) valid() bool {
	return strings.TrimSpace(i.Name) != "" && utf8.RuneCountInString(i.Name) <= 80 &&
		i.Price > 0 && i.Price <= 1000000 && math.Abs(i.Price*100-math.Round(i.Price*100)) < 0.00001 &&
		strings.TrimSpace(i.Size) != "" && len(i.Size) <= 80 && i.Serves >= 1 && i.Serves <= 100 &&
		len(i.Days) == len(sanitizeWeekdays(i.Days)) && validMenuDates(i.Dates) &&
		len(i.Photos) <= maxMenuItemImages
}

func (d *vendorDocket) editable() bool {
	return d.State == "editing" || d.State == "paused" || d.State == "ready"
}

func (d *vendorDocket) change(action string, p docketPlan) error {
	switch {
	case action == "pause" && d.State == "running", action == "revoke" && d.State == "delegated":
		d.stop()
		return nil
	case action == "delegate" && d.State == "finished", action == "finishAndDelegate" && d.State == "ready":
		if !slices.ContainsFunc(d.Plan.Items, func(i docketItem) bool { return !i.Submitted }) {
			return errDocket
		}
		d.Plan.Notes = ""
		d.State = "delegated"
		d.grant(menuScope, 7*24*time.Hour)
	case action == "finish" && d.State == "ready":
		d.State = "finished"
		d.Plan.Notes = ""
	case (action == "save" || action == "run") && d.editable():
		if len(p.Items) < 1 || len(p.Items) > 12 || utf8.RuneCountInString(p.Notes) > 400 ||
			!slices.Contains([]string{"INR", "AUD", "NZD"}, p.Currency) ||
			(d.Plan.Currency != "" && p.Currency != d.Plan.Currency) || utf8.RuneCountInString(p.Kitchen) > 80 {
			return errDocket
		}
		if p.Open != "" || p.Close != "" || len(p.Weekdays) > 0 {
			start, err := time.Parse("15:04", p.Open)
			end, endErr := time.Parse("15:04", p.Close)
			if err != nil || endErr != nil || !end.After(start) || len(p.Weekdays) == 0 || len(p.Weekdays) != len(sanitizeWeekdays(p.Weekdays)) {
				return errDocket
			}
		}
		if action == "run" && d.State == "paused" && d.Plan.Notes == p.Notes {
			// Edits to a dish or photo already moved the record to editing.
			d.State = "running"
			d.grant(draftScope, 30*time.Minute)
			d.Revision++
			return nil
		}
		// Gallery IDs and generated text are server-owned. Only the photo endpoint
		// can attach bytes. Items retain their slots across edits.
		for n := range p.Items {
			i := &p.Items[n]
			photos := []uuid.UUID{}
			if n < len(d.Plan.Items) {
				photos = d.Plan.Items[n].Photos
			}
			i.Photos, i.Description, i.Submitted = photos, "", false
			if !i.valid() || (action == "run" && len(i.Photos) == 0) {
				return errDocket
			}
		}
		if len(p.Items) < len(d.Plan.Items) {
			return errDocket
		}
		p.Description, p.Step = "", 0
		d.Plan = p
		d.State = "editing"
		if action == "run" {
			d.State = "running"
			d.grant(draftScope, 30*time.Minute)
		}
	default:
		return errDocket
	}
	d.Revision++
	return nil
}

func (d *vendorDocket) accept(revision int64, copy string) bool {
	if !d.authorized(draftScope, time.Now()) || d.Revision != revision {
		return false
	}
	if d.Plan.Step == 0 {
		d.Plan.Description = copy
	} else {
		d.Plan.Items[d.Plan.Step-1].Description = copy
	}
	d.Plan.Step++
	d.Revision++
	d.Attempts = 0
	now := time.Now()
	d.NextAt = &now
	if d.Plan.Step > len(d.Plan.Items) {
		d.State, d.NextAt = "ready", nil
		d.GrantID, d.Scope, d.ExpiresAt = nil, "", nil
	}
	return true
}

func docketOwner(c *gin.Context) (uuid.UUID, bool) {
	c.Header("Cache-Control", "private, no-store")
	uid, ok := middleware.GetUserID(c)
	owner, scoped := middleware.KitchenUserID(c)
	if !ok || !scoped || uid != owner || os.Getenv("DOCKET_START_QUEUE") == "" || os.Getenv("DOCKET_WORK_QUEUE") == "" {
		c.Status(404)
		return uuid.Nil, false
	}
	return uid, true
}

func VendorDocket(c *gin.Context) {
	uid, ok := docketOwner(c)
	if !ok {
		return
	}
	db := database.DB.WithContext(c.Request.Context())
	var d vendorDocket
	err := db.Where("user_id = ?", uid).First(&d).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		var count int64
		if err := db.Model(&models.ChefProfile{}).Where("user_id = ? AND (is_verified OR id IN (?))", uid, db.Model(&models.ApprovalRequest{}).Select("chef_id").Where("type = ?", models.ApprovalKitchenOnboarding)).Count(&count).Error; err != nil {
			c.Status(503)
			return
		}
		if count != 0 {
			c.Status(404)
			return
		}
		d = vendorDocket{State: "editing", UserID: uid, Plan: docketPlan{Items: []docketItem{}}}
	} else if err != nil {
		c.Status(503)
		return
	}
	if c.Request.Method == http.MethodGet {
		c.JSON(200, d)
		return
	}
	var input struct {
		GrantID  uuid.UUID  `json:"grantId"`
		ID       uuid.UUID  `json:"id"`
		Action   string     `json:"action"`
		Revision int64      `json:"revision"`
		Plan     docketPlan `json:"plan"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 65536))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
		c.Status(400)
		return
	}
	if input.ID != d.ID || (input.Revision != d.Revision && input.Action != "revoke" && input.Action != "pause") {
		c.Status(409)
		return
	}
	// Revocation follows the active grant across checkpoints, never a replacement.
	if input.Action == "revoke" || input.Action == "pause" {
		if d.GrantID == nil || input.GrantID != *d.GrantID {
			c.Status(409)
			return
		}
		input.Revision = d.Revision
	}
	if input.Action == "run" {
		n, err := services.GetRedisClient().IncrAndExpire(c.Request.Context(), "docket:"+uid.String()+":"+time.Now().UTC().Format(time.DateOnly), 25*time.Hour)
		if err != nil {
			c.Status(503)
			return
		}
		if n > 8 {
			c.Status(429)
			return
		}
	}
	previous := d.GrantID
	if d.change(input.Action, input.Plan) != nil {
		c.Status(422)
		return
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		if input.Revision != 0 {
			return d.persist(tx, input.Revision, previous, input.Action)
		}
		d.ID = uuid.New()
		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&d)
		if result.Error == nil && result.RowsAffected != 1 {
			return errDocket
		}
		return result.Error
	})
	if errors.Is(err, errDocket) {
		c.Status(409)
	} else if err != nil {
		c.Status(503)
	} else {
		c.JSON(200, d)
	}
}

func DocketImage(c *gin.Context) {
	uid, ok := docketOwner(c)
	if !ok {
		return
	}
	db := database.DB.WithContext(c.Request.Context())
	if c.Request.Method == http.MethodGet {
		var photo docketPhoto
		id, err := uuid.Parse(c.Param("photo"))
		if err != nil || db.Where("id = ? AND docket_id IN (?)", id, db.Model(&vendorDocket{}).Select("id").Where("user_id = ?", uid)).First(&photo).Error != nil {
			c.Status(404)
			return
		}
		if c.Query("format") == "json" {
			c.JSON(200, gin.H{"jpeg": photo.JPEG})
			return
		}
		c.Data(200, "image/jpeg", photo.JPEG)
		return
	}
	slot, err := strconv.Atoi(c.Query("slot"))
	if err != nil || slot < 0 {
		c.Status(400)
		return
	}
	var buf bytes.Buffer
	remove := c.Query("remove")
	if remove == "" {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20)
		file, _, err := c.Request.FormFile("file")
		if err != nil {
			c.Status(400)
			return
		}
		defer file.Close()
		cfg, err := jpeg.DecodeConfig(file)
		if err != nil || cfg.Width*cfg.Height > 16000000 {
			c.Status(422)
			return
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			c.Status(400)
			return
		}
		if _, ok := inspectUpload(c, file); !ok {
			return
		}
		img, err := jpeg.Decode(file)
		if err != nil || jpeg.Encode(&buf, img, nil) != nil || buf.Len() > 1<<20 {
			c.Status(422)
			return
		}
	}
	var d vendorDocket
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id = ?", uid).First(&d).Error; err != nil {
			return err
		}
		if c.Query("docket") != d.ID.String() || !d.editable() || strconv.FormatInt(d.Revision, 10) != c.Query("revision") || slot >= len(d.Plan.Items) {
			return errDocket
		}
		i := &d.Plan.Items[slot]
		if remove != "" {
			id, err := uuid.Parse(remove)
			at := slices.Index(i.Photos, id)
			if err != nil || at < 0 {
				return errDocket
			}
			if err := tx.Where("docket_id = ? AND id = ?", d.ID, id).Delete(&docketPhoto{}).Error; err != nil {
				return err
			}
			i.Photos = slices.Delete(i.Photos, at, at+1)
		} else {
			if len(i.Photos) >= maxMenuItemImages {
				return errDocket
			}
			p := docketPhoto{ID: uuid.New(), DocketID: d.ID, JPEG: buf.Bytes()}
			if err := tx.Create(&p).Error; err != nil {
				return err
			}
			i.Photos = append(i.Photos, p.ID)
		}
		d.Revision++
		d.State, d.Plan.Step = "editing", 0
		d.Plan.Description = ""
		for n := range d.Plan.Items {
			d.Plan.Items[n].Description = ""
		}
		return tx.Save(&d).Error
	})
	if errors.Is(err, errDocket) || errors.Is(err, gorm.ErrRecordNotFound) {
		c.Status(409)
	} else if err != nil {
		c.Status(503)
	} else {
		c.JSON(200, d)
	}
}
