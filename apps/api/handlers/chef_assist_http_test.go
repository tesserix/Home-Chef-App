package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestMenuPhotoReview(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/review" || r.Header.Get("Authorization") != "Bearer internal" {
			w.WriteHeader(401)
			return
		}
		fmt.Fprint(w, `{"fix":"none","name":"Rice bowl","price":199}`)
	}))
	defer server.Close()
	t.Setenv("CHEF_AGENT_URL", server.URL)
	t.Setenv("CHEF_AGENT_TOKEN", "internal")
	for _, tc := range []struct {
		user bool
		body string
		code int
	}{{false, "", 401}, {true, "not a photo", 415}, {true, "\xff\xd8\xff\xe0", 200}} {
		router := gin.New()
		router.POST("/", func(c *gin.Context) {
			if tc.user {
				c.Set("userID", uuid.New())
			}
			NewMenuHandler().ReviewPhoto(c)
		})
		var buf bytes.Buffer
		form := multipart.NewWriter(&buf)
		part, err := form.CreateFormFile("file", "dish.jpg")
		require.NoError(t, err)
		fmt.Fprint(part, tc.body)
		form.Close()
		req := httptest.NewRequest("POST", "/", &buf)
		req.Header.Set("Content-Type", form.FormDataContentType())
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		require.Equal(t, tc.code, resp.Code)
		require.NotContains(t, resp.Body.String(), "price")
	}
}

func TestMenuMarketPublicOnly(t *testing.T) {
	dsn := os.Getenv("CHEF_TEST_DSN")
	if dsn == "" {
		t.Skip("disposable PostgreSQL required")
	}
	t.Setenv("FE3DR_MARKET_SEARCH", "false")
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	old := database.DB
	database.DB = db
	defer func() { database.DB = old }()
	exec := func(s string, args ...any) { require.NoError(t, db.Exec(s, args...).Error) }
	exec("CREATE TEMP TABLE chef_profiles(id uuid,user_id uuid,city text,payout_country text,mode text,deleted_at timestamptz,is_verified bool,is_active bool,fssai_override_until timestamptz)")
	exec("CREATE TEMP TABLE chef_documents(chef_id uuid,type text,status text,expiry_date timestamptz)")
	exec("CREATE TEMP TABLE menu_items(chef_id uuid,name text,price numeric,portion_size text,mode text,deleted_at timestamptz,is_available bool,is_approved bool,is_combo bool,available_days integer[])")
	own := uuid.New()
	for _, v := range []struct {
		price    int
		size     string
		approved bool
	}{{300, "250g", true}, {250, "0.25 kg", true}, {10, "250 gm", false}, {55, "500g", true}, {110, "250g", true}} {
		id := uuid.New()
		if v.price == 110 {
			exec("INSERT INTO chef_documents VALUES(?,?,?,now()-interval '2 days')", id, models.DocFSSAILicense, models.DocStatusVerified)
		}
		if v.price == 300 {
			id = own
		}
		exec("INSERT INTO chef_profiles VALUES(?,?,'Pune','IN','live',NULL,true,true,NULL)", id, id)
		exec("INSERT INTO menu_items VALUES(?,'Chicken Curry',?,?,'live',NULL,true,?,false,NULL)", id, v.price, v.size, v.approved)
	}
	r := gin.New()
	r.POST("/", func(c *gin.Context) { c.Set("userID", own); NewMenuHandler().CompareMenu(c) })
	resp := httptest.NewRecorder()
	r.ServeHTTP(resp, httptest.NewRequest("POST", "/", strings.NewReader(`{"name":"Chicken Curry","portion":"250 Gm"}`)))
	require.Equal(t, 200, resp.Code)
	var result map[string]any
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &result))
	require.Equal(t, 250., result["low"])
	require.Equal(t, 250., result["high"])
	require.NotContains(t, resp.Body.String(), "chef")
	require.NotContains(t, resp.Body.String(), own.String())
}

func TestMenuPriceApproval(t *testing.T) {
	t.Setenv("CHEF_AGENT_URL", "")
	t.Setenv("FE3DR_LEGACY_PRICE_CLIENTS", "")
	dsn := os.Getenv("CHEF_TEST_DSN")
	if dsn == "" {
		t.Skip("disposable PostgreSQL required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	old := database.DB
	database.DB = db
	defer func() { database.DB = old }()
	schema := fmt.Sprintf("price_%x", uuid.New())
	exec := func(s string, args ...any) { require.NoError(t, db.Exec(s, args...).Error) }
	exec("CREATE SCHEMA " + schema)
	defer exec("DROP SCHEMA " + schema + " CASCADE")
	exec("SET search_path TO " + schema)
	exec("CREATE TABLE chef_profiles(id uuid,user_id uuid,payout_country text,vertical text,sells_bakery boolean,deleted_at timestamptz)")
	exec("CREATE TABLE menu_items(id uuid,chef_id uuid,price numeric,updated_at timestamptz,deleted_at timestamptz)")
	own, item := uuid.New(), uuid.New()
	exec("INSERT INTO chef_profiles VALUES(?,?,'IN','kitchen',false,NULL)", own, own)
	exec("INSERT INTO menu_items VALUES(?,?,250,NULL,NULL)", item, own)
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("userID", own); c.Next() })
	r.GET("/price-guide", NewMenuHandler().PriceGuide)
	r.PUT("/:itemId", NewMenuHandler().UpdateMenuItem)
	get := httptest.NewRecorder()
	r.ServeHTTP(get, httptest.NewRequest("GET", "/price-guide", nil))
	require.JSONEq(t, `{"priceGuide":500,"photoReview":false}`, get.Body.String())
	update := func(body string, status int, price int) {
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, httptest.NewRequest("PUT", "/"+item.String(), strings.NewReader(body)))
		require.Equal(t, status, resp.Code)
		var actual int
		require.NoError(t, db.Raw("SELECT price FROM menu_items").Scan(&actual).Error)
		require.Equal(t, price, actual)
	}
	update(`{"price":700}`, 422, 250)
	premium := `{"price":700,"priceReview":{"reason":"Family portion for four adults","acknowledged":true}}`
	// Deliberately omit the approvals table first. A failed audit must roll back the price.
	update(premium, 500, 250)
	require.NoError(t, db.Migrator().CreateTable(&models.ApprovalRequest{}))
	update(premium, 200, 700)
	var stored string
	require.NoError(t, db.Raw("SELECT submitted_data->'priceReview'->>'reason' FROM approval_requests").Scan(&stored).Error)
	require.Equal(t, "Family portion for four adults", stored)
	update(`{"price":700}`, 200, 700)
}
