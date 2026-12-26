package handlers

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestKitchenTeamLifecycle(t *testing.T) {
	dsn := os.Getenv("KITCHEN_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(1)
	schema := "team_" + uuid.New().String()[:8]
	if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	if err := db.Exec("SET search_path TO " + schema).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE users(id uuid primary key, email text, auth_pool text, role text default 'customer', is_active boolean default true, deleted_at timestamptz); CREATE TABLE chef_profiles(id uuid primary key, user_id uuid unique, business_name text, is_verified boolean, payout_country text, address_line1 text)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&models.KitchenMember{}, &models.KitchenInvite{}, &models.KitchenEvent{}); err != nil {
		t.Fatal(err)
	}
	old := database.DB
	database.DB = db
	defer func() { database.DB = old }()
	owner, chef, other, kitchen := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for id, email := range map[uuid.UUID]string{owner: "owner@example.org", chef: "chef@example.org", other: "other@example.org"} {
		if err := db.Exec("INSERT INTO users(id,email,auth_pool) VALUES (?,?,'business')", id, email).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec("INSERT INTO chef_profiles VALUES (?,?,'Olive',true,'AU','Private')", kitchen, owner).Error; err != nil {
		t.Fatal(err)
	}
	var code string
	h := KitchenTeam{Send: func(email, name, role, secret string) error {
		if email != "chef@example.org" || name != "Olive" {
			t.Fatal("wrong recipient or kitchen")
		}
		code = secret
		return nil
	}}
	call := func(actor uuid.UUID, action, role, token string, target uuid.UUID, want int) {
		t.Helper()
		payload, _ := json.Marshal(gin.H{"action": action, "kitchenId": kitchen, "email": "Chef@example.org", "role": role, "code": token, "target": target})
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/api/v1/chef/team", bytes.NewReader(payload))
		c.Set("userID", actor)
		h.Change(c)
		if w.Code != want {
			t.Fatalf("%s: expected %d, got %d %s", action, want, w.Code, w.Body.String())
		}
	}
	call(owner, "leave", "", "", owner, 409)
	call(other, "invite", "owner", "", chef, 403)
	call(owner, "invite", "admin", "", chef, 400)
	// Four active co-owners and one outstanding invitation reserve all five places.
	for i := 0; i < 4; i++ {
		if err := db.Create(&models.KitchenMember{KitchenID: kitchen, UserID: uuid.New(), Role: "owner"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	reserved := uuid.New()
	if err := db.Exec("INSERT INTO kitchen_invites(id,kitchen_id,email,role,digest,inviter,expires_at) VALUES (?,?,'reserved@example.org','owner','reserved',?,now()+interval '1 hour')", reserved, kitchen, owner).Error; err != nil {
		t.Fatal(err)
	}
	call(owner, "invite", "owner", "", chef, 409)
	if code != "" {
		t.Fatal("over-capacity invitation sent")
	}
	if err := db.Exec("UPDATE kitchen_invites SET expires_at=now()-interval '1 hour' WHERE id=?", reserved).Error; err != nil {
		t.Fatal(err)
	}
	call(owner, "invite", "owner", "", chef, 200)
	call(owner, "resend", "", "", reserved, 409)
	call(chef, "accept", "", code, chef, 200)
	call(owner, "remove", "", "", chef, 200)
	if err := db.Exec("DELETE FROM kitchen_members WHERE kitchen_id=?", kitchen).Error; err != nil {
		t.Fatal(err)
	}
	call(owner, "revoke", "", "", reserved, 200)
	call(owner, "invite", "chef", "", chef, 200)
	if code == "" {
		t.Fatal("missing invitation")
	}
	call(other, "accept", "", code, chef, 403)
	call(chef, "accept", "owner", code, chef, 200)
	call(chef, "accept", "", code, chef, 403)
	call(chef, "invite", "owner", "", other, 403)
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		c.Set("userID", chef)
		c.Set(middleware.CtxAuthPool, models.PoolBusiness)
	})
	check := func(c *gin.Context) {
		actor, _ := middleware.GetUserID(c)
		key, _ := middleware.KitchenUserID(c)
		if actor != chef || key != owner {
			t.Fatal("actor and kitchen must stay distinct")
		}
		c.Status(204)
	}
	engine.GET("/api/v1/chef/team/activity", middleware.KitchenScope(), middleware.RequireChef(), h.Activity)
	if err := db.Exec("ALTER TABLE chef_profiles ADD COLUMN mode text DEFAULT 'live'; CREATE TABLE orders(id uuid,chef_id uuid,mode text,status text,payment_status text,deleted_at timestamptz); CREATE TABLE meal_plan_days(order_id uuid)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO orders VALUES (gen_random_uuid(),?,'live','pending','completed',NULL),(gen_random_uuid(),?,'live','pending','pending',NULL),(gen_random_uuid(),?,'live','pending','completed',NULL)", kitchen, kitchen, uuid.New()).Error; err != nil {
		t.Fatal(err)
	}
	alerts := httptest.NewRecorder()
	engine.ServeHTTP(alerts, httptest.NewRequest("GET", "/api/v1/chef/team/activity?kitchenId="+kitchen.String(), nil))
	var activity struct {
		Pending int
		Role    string
	}
	if alerts.Code != 200 || json.Unmarshal(alerts.Body.Bytes(), &activity) != nil || activity.Pending != 1 || activity.Role != "chef" {
		t.Fatalf("wrong kitchen alerts %s", alerts.Body.String())
	}
	engine.GET("/api/v1/chef/profile", middleware.KitchenScope(), middleware.RequireChef(), (&ChefHandler{}).GetChefProfile)
	engine.PUT("/api/v1/chef/profile", middleware.KitchenScope(), middleware.RequireChef(), check)
	engine.GET("/api/v1/chef/orders", middleware.KitchenScope(), middleware.RequireChef(), check)
	engine.GET("/api/v1/chef/payout", middleware.KitchenScope(), middleware.RequireChef(), check)
	request := func(route string, id uuid.UUID, expected int) {
		t.Helper()
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/chef/"+route+"?kitchenId="+id.String(), nil))
		if w.Code != expected {
			t.Fatalf("%s: got %d, want %d", route, w.Code, expected)
		}
	}
	profile := httptest.NewRecorder()
	engine.ServeHTTP(profile, httptest.NewRequest("GET", "/api/v1/chef/profile?kitchenId="+kitchen.String(), nil))
	var summary map[string]any
	if profile.Code != 200 || json.Unmarshal(profile.Body.Bytes(), &summary) != nil || summary["businessName"] != "Olive" || summary["country"] != "AU" || summary["userId"] != nil || summary["addressLine1"] != nil {
		t.Fatalf("unsafe or unusable chef summary: %s", profile.Body.String())
	}
	write := httptest.NewRecorder()
	engine.ServeHTTP(write, httptest.NewRequest("PUT", "/api/v1/chef/profile?kitchenId="+kitchen.String(), nil))
	if write.Code != 403 {
		t.Fatalf("chef changed profile: %d", write.Code)
	}
	request("orders", kitchen, 204)
	request("orders", uuid.New(), 403)
	request("payout", kitchen, 403)
	db.Exec("UPDATE chef_profiles SET is_verified=false")
	request("orders", kitchen, 403)
	db.Exec("UPDATE chef_profiles SET is_verified=true")
	call(owner, "role", "owner", "", chef, 200)
	request("payout", kitchen, 204)
	call(chef, "remove", "", "", other, 404)
	call(chef, "leave", "", "", chef, 200)
	request("orders", kitchen, 403)
	call(chef, "invite", "chef", "", other, 403)
	call(owner, "invite", "chef", "", chef, 200)
	if err := db.Exec("UPDATE kitchen_invites SET expires_at=now()-interval '1 day'").Error; err != nil {
		t.Fatal(err)
	}
	call(chef, "accept", "", code, chef, 403)
	var pending models.KitchenInvite
	if err := db.First(&pending).Error; err != nil {
		t.Fatal(err)
	}
	expired := code
	call(owner, "resend", "", "", pending.ID, 200)
	call(chef, "accept", "", expired, chef, 403)
	call(owner, "revoke", "", "", pending.ID, 200)
	call(chef, "accept", "", code, chef, 403)
	call(owner, "invite", "owner", "", chef, 200)
	call(chef, "accept", "", code, chef, 200)
	list := func(user uuid.UUID, members int) {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/api/v1/chef/team?teamId="+kitchen.String(), nil)
		c.Set("userID", user)
		h.List(c)
		var result struct {
			Members  []teamPerson
			Kitchens []kitchenChoice
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Members) != members {
			t.Fatalf("team list %d %s", w.Code, w.Body.String())
		}
		if members == 0 && len(result.Kitchens) != 0 {
			t.Fatal("foreign kitchen visible")
		}
	}
	list(other, 0)
	list(owner, 2)
	call(owner, "leave", "", "", owner, 200)
	list(owner, 0)
	list(chef, 1)
	var userRole string
	if err := db.Raw("SELECT role FROM users WHERE id=?", chef).Scan(&userRole).Error; err != nil || userRole != "chef" {
		t.Fatalf("verified successor cannot log in as chef: %s", userRole)
	}
	call(chef, "leave", "", "", chef, 409)
	var count int64
	if err := db.Model(&models.KitchenEvent{}).Count(&count).Error; err != nil || count != 14 {
		t.Fatalf("events %d: %v", count, err)
	}
}

func TestKitchenTeamEmailUnavailable(t *testing.T) {
	if err := SendKitchenInvitation("cook@example.invalid", "Olive", "chef", "dummy"); err == nil {
		t.Fatal("an unconfigured email service must not report an invitation delivered")
	}
}
