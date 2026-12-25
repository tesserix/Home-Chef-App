package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"gorm.io/gorm"
)

// These INR guides mirror the chef app's existing parity guidance. They
// are not measurements of a local restaurant's prices.
func priceGuide(chef models.ChefProfile) int {
	if chef.PayoutCountry != "" && !strings.EqualFold(chef.PayoutCountry, "IN") {
		return 0
	}
	if chef.OffersBakery() {
		return 2500
	}
	return 500
}

type PriceReview struct {
	Reason       string `json:"reason"`
	Acknowledged bool   `json:"acknowledged"`
}

func validReview(chef models.ChefProfile, price float64, r *PriceReview) bool {
	guide := priceGuide(chef)
	if guide == 0 || price < float64(guide) {
		return true
	}
	if r == nil || !r.Acknowledged {
		return false
	}
	r.Reason = strings.TrimSpace(r.Reason)
	n := utf8.RuneCountInString(r.Reason)
	letters := map[rune]bool{}
	for _, c := range strings.ToLower(r.Reason) {
		if unicode.IsLetter(c) {
			letters[c] = true
		}
	}
	return n >= 15 && n <= 400 && len(letters) >= 4
}

func checkPrice(c *gin.Context, chef models.ChefProfile, price float64, review *PriceReview) (gin.H, bool) {
	// Remove the transition switch after all vendor clients accept price reviews.
	if review == nil && priceGuide(chef) > 0 && price >= float64(priceGuide(chef)) && os.Getenv("FE3DR_LEGACY_PRICE_CLIENTS") == "true" {
		return gin.H{"legacyClient": true, "guideINR": priceGuide(chef), "priceINR": price, "retentionRiskAcknowledged": false}, true
	}
	if price <= 0 || !validReview(chef, price, review) {
		c.JSON(422, gin.H{"error": "Explain this price in 15–400 characters and acknowledge the risk of fewer repeat orders.", "priceGuide": priceGuide(chef)})
		return nil, false
	}
	guide := priceGuide(chef)
	if guide == 0 || price < float64(guide) {
		return nil, true
	}
	return gin.H{"guideINR": guide, "priceINR": price, "reason": review.Reason, "retentionRiskAcknowledged": true, "reviewIfOrdersFall": true}, true
}

type photoSuggestion struct {
	Fix         string `json:"fix"`
	Name        string `json:"name"`
	Description string `json:"description"`
	JPEG        []byte `json:"jpeg"`
}

const maxPhoto = 5 << 20

// Review is ephemeral. Only a subsequent normal upload can store a photo.
func (h *MenuHandler) ReviewPhoto(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if _, ok := middleware.GetUserID(c); !ok {
		c.AbortWithStatus(401)
		return
	}
	endpoint, err := url.Parse(os.Getenv("CHEF_AGENT_URL"))
	token := os.Getenv("CHEF_AGENT_TOKEN")
	if err != nil || endpoint.Host == "" || token == "" || (endpoint.Scheme != "https" && !(endpoint.Scheme == "http" && (endpoint.Hostname() == "127.0.0.1" || endpoint.Hostname() == "localhost"))) {
		c.Status(503)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPhoto+65536)
	f, _, err := c.Request.FormFile("file")
	if err != nil {
		c.Status(400)
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPhoto+1))
	if err != nil || len(data) > maxPhoto {
		c.Status(413)
		return
	}
	mime := http.DetectContentType(data)
	if mime != "image/jpeg" && mime != "image/png" && mime != "image/webp" {
		c.Status(415)
		return
	}
	if _, ok := inspectUpload(c, bytes.NewReader(data)); !ok {
		return
	}
	holdForOCR(c) // Allow the full review budget after OCR.
	ctx, cancel := context.WithTimeout(c.Request.Context(), 16*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.JoinPath("review").String(), bytes.NewReader(data))
	if err != nil {
		c.Status(503)
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mime)
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		c.Status(503)
		return
	}
	defer res.Body.Close()
	var result photoSuggestion
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 7<<20)).Decode(&result) != nil || len(result.JPEG) > maxPhoto ||
		(len(result.JPEG) > 0 && http.DetectContentType(result.JPEG) != "image/jpeg") || len(result.Name) > 320 || len(result.Description) > 1200 {
		c.Status(503)
		return
	}
	switch result.Fix {
	case "none", "retake":
		result.JPEG = nil
	case "brighten", "dim", "contrast":
	default:
		c.Status(503)
		return
	}
	c.JSON(200, result)
}

// PriceGuide also serves pre-approval chefs who cannot use dashboard routes.
func (h *MenuHandler) PriceGuide(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	uid, ok := middleware.KitchenUserID(c)
	if !ok {
		c.Status(401)
		return
	}
	var chef models.ChefProfile
	err := database.DB.WithContext(c.Request.Context()).Select("payout_country", "vertical", "sells_bakery").Where("user_id = ?", uid).First(&chef).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		c.Status(503)
		return
	}
	c.JSON(200, gin.H{"priceGuide": priceGuide(chef), "photoReview": os.Getenv("CHEF_AGENT_URL") != "" && os.Getenv("CHEF_AGENT_TOKEN") != ""})
}
