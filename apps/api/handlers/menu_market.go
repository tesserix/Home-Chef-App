package handlers

import (
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/database"
	"github.com/homechef/api/internal/market"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
)

var weight = regexp.MustCompile(`^([0-9]{1,5}(?:\.[0-9]{1,3})?)\s*(g|gm|gms|grams?|kg)$`)

func grams(s string) int {
	m := weight.FindStringSubmatch(strings.ToLower(strings.TrimSpace(s)))
	if m == nil {
		return 0
	}
	n, _ := strconv.ParseFloat(m[1], 64)
	if m[2] == "kg" {
		n *= 1000
	}
	if n > 10000 || math.Abs(n-math.Round(n)) > 1e-7 {
		return 0
	}
	return int(math.Round(n))
}

func (h *MenuHandler) CompareMenu(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	uid, ok := middleware.KitchenUserID(c)
	if !ok {
		c.Status(401)
		return
	}
	var in struct {
		Name    string `json:"name" binding:"required,max=100"`
		Portion string `json:"portion" binding:"required,max=60"`
	}
	if c.ShouldBindJSON(&in) != nil || grams(in.Portion) == 0 {
		c.JSON(422, gin.H{"error": "Enter a single weight such as 250 g"})
		return
	}
	db := database.DB.WithContext(c.Request.Context())
	var chef models.ChefProfile
	if db.Where("user_id = ?", uid).First(&chef).Error != nil || chef.IsTestMode() || chef.PayoutCountry != "IN" || strings.TrimSpace(chef.City) == "" {
		c.Status(403)
		return
	}
	q := market.MarketQuery{Dish: strings.ToLower(strings.TrimSpace(in.Name)), City: strings.ToLower(strings.TrimSpace(chef.City)), Grams: grams(in.Portion)}
	var rows []struct {
		ChefID      uuid.UUID
		Price       float64
		PortionSize string
	}
	visible := db.Model(&models.ChefProfile{}).Select("id").
		Where("id <> ? AND lower(trim(city))=? AND payout_country='IN' AND mode='live' AND is_verified AND is_active", chef.ID, q.City).
		Scopes(services.ExcludeFSSAILocked)
	clause, today := services.MenuScheduleClause(services.TodayWeekday())
	err := db.Table("menu_items m").Select("m.chef_id,m.price,m.portion_size").
		Where("m.chef_id IN (?) AND lower(trim(m.name))=?", visible, q.Dish).
		Where(clause, today).
		Where("m.mode='live' AND m.deleted_at IS NULL AND m.is_available AND m.is_approved AND NOT m.is_combo AND m.price>0").
		Order("m.price ASC").Limit(500).Scan(&rows).Error
	if err != nil {
		c.Status(503)
		return
	}
	seen := map[uuid.UUID]bool{}
	var prices []float64
	for _, row := range rows {
		if grams(row.PortionSize) == q.Grams && !seen[row.ChefID] {
			seen[row.ChefID] = true
			prices = append(prices, row.Price)
		}
	}
	online, pending := services.MenuMarket(c.Request.Context(), chef.ID, q)
	out := gin.H{"online": online.Quotes, "detail": online.Detail, "pending": pending, "grams": q.Grams}
	if len(prices) > 0 {
		out["low"] = prices[0]
		out["high"] = prices[len(prices)-1]
	}
	c.JSON(200, out)
}
