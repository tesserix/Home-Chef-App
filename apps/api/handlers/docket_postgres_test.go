package handlers

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestDocketPostgres(t *testing.T) {
	dsn := os.Getenv("HOMECHEF_INITIAL_SCHEMA_TEST_DSN")
	if dsn == "" {
		t.Skip("requires the disposable hosted PostgreSQL fixture")
	}
	require.Contains(t, dsn, "127.0.0.1:5432/homechef_regional_test")
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	defer conn.Close()
	tx := db.Begin()
	defer tx.Rollback()
	require.NoError(t, tx.Exec("CREATE SCHEMA docket_fixture").Error)
	require.NoError(t, tx.Exec("SET LOCAL search_path TO docket_fixture").Error)
	require.NoError(t, tx.Exec("CREATE TABLE users (id uuid PRIMARY KEY, auth_pool text, is_active boolean, deactivated_at timestamptz, deleted_at timestamptz)").Error)
	require.NoError(t, tx.Exec("CREATE TABLE chef_profiles (id uuid, user_id uuid, business_name text, is_verified boolean, deleted_at timestamptz)").Error)
	require.NoError(t, tx.Exec("CREATE TABLE approval_requests (chef_id uuid, type text, deleted_at timestamptz)").Error)
	migration, err := os.ReadFile("../migrations/20261227000001_vendor_dockets.up.sql")
	require.NoError(t, err)
	for _, stmt := range strings.Split(string(migration), ";") {
		if strings.TrimSpace(stmt) != "" {
			require.NoError(t, tx.Exec(stmt).Error)
		}
	}
	owner := uuid.New()
	require.NoError(t, tx.Exec("INSERT INTO users (id, auth_pool, is_active) VALUES (?, ?, true)", owner, "business").Error)
	previous := database.DB
	database.DB = tx
	defer func() { database.DB = previous }()
	t.Setenv("DOCKET_START_QUEUE", "fixture")
	t.Setenv("DOCKET_WORK_QUEUE", "fixture")
	t.Setenv("FE3DR_PRIVATE_OCR", "disabled")
	actor := owner
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("userID", actor) })
	router.POST("/draft", VendorDocket)
	router.POST("/photos", DocketImage)
	router.GET("/photos/:photo", DocketImage)
	send := func(req *http.Request, status int) vendorDocket {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code)
		var d vendorDocket
		if status == 200 && req.Method == "POST" {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &d))
		}
		return d
	}
	save := func() *http.Request {
		return httptest.NewRequest("POST", "/draft", strings.NewReader(`{"action":"save","revision":0,"plan":{"currency":"AUD","items":[{"name":"Soup","size":"Bowl","price":8,"serves":1}]}}`))
	}
	d := send(save(), 200)
	send(save(), 409)
	upload := func(rev int64) *http.Request {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		f, err := form.CreateFormFile("file", "dish.jpg")
		require.NoError(t, err)
		require.NoError(t, jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 20, 20)), nil))
		require.NoError(t, form.Close())
		req := httptest.NewRequest("POST", "/photos?slot=0&docket="+d.ID.String()+"&revision="+strconv.FormatInt(rev, 10), &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		return req
	}
	for range 5 {
		d = send(upload(d.Revision), 200)
	}
	require.Len(t, d.Plan.Items[0].Photos, 5)
	send(upload(d.Revision), 409)
	path := "/photos/" + d.Plan.Items[0].Photos[0].String()
	send(httptest.NewRequest("GET", path, nil), 200)
	actor = uuid.New()
	send(httptest.NewRequest("GET", path, nil), 404)
	send(upload(d.Revision), 409)
	actor = owner
	command := func(action string, id uuid.UUID, revision int64, grant *uuid.UUID, status int) vendorDocket {
		body, err := json.Marshal(gin.H{"action": action, "id": id, "revision": revision, "grantId": grant})
		require.NoError(t, err)
		return send(httptest.NewRequest("POST", "/draft", bytes.NewReader(body)), status)
	}
	require.NoError(t, tx.Exec("CREATE TABLE notifications (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), user_id uuid, type text, title text, message text, data jsonb, is_read boolean, read_at timestamptz, created_at timestamptz)").Error)
	require.NoError(t, tx.Migrator().CreateTable(&models.OutboxEvent{}))
	var calls atomic.Int32
	agent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var brief struct {
			Kind  string `json:"kind"`
			Photo []byte `json:"photo"`
		}
		if r.URL.Path != "/docket" || json.NewDecoder(r.Body).Decode(&brief) != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch calls.Add(1) {
		case 1:
			if brief.Kind != "kitchen" || len(brief.Photo) != 0 {
				t.Error("expected kitchen brief without photo")
			}
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		case 3:
			if brief.Kind != "dish" || len(brief.Photo) == 0 {
				t.Error("expected saved photo on resume")
			}
		default:
			t.Error("duplicate inference")
		}
		_, _ = w.Write([]byte(`{"description":"A simple bowl of soup prepared with fresh vegetables and herbs."}`))
	}))
	defer agent.Close()
	t.Setenv("CHEF_AGENT_URL", agent.URL)
	t.Setenv("CHEF_AGENT_TOKEN", "fixture")
	read := func() vendorDocket {
		var saved vendorDocket
		require.NoError(t, tx.First(&saved, "id = ?", d.ID).Error)
		return saved
	}
	start := func(saved vendorDocket) docketJob {
		rev := saved.Revision
		require.NoError(t, saved.change("run", saved.Plan))
		require.NoError(t, saved.persist(tx, rev, nil, "run"))
		return docketJob{saved.ID, saved.Revision}
	}
	first := start(d)
	require.NoError(t, processDocket(t.Context(), first))
	require.NoError(t, processDocket(t.Context(), first))
	checkpoint := read()
	require.Equal(t, 1, checkpoint.Plan.Step)
	require.NotEmpty(t, checkpoint.Plan.Description)
	stale := docketJob{d.ID, checkpoint.Revision}
	require.ErrorContains(t, processDocket(t.Context(), stale), "503")
	require.Equal(t, checkpoint.Revision, read().Revision)
	command("pause", d.ID, first.Revision, checkpoint.GrantID, 200)
	paused := read()
	require.Equal(t, "paused", paused.State)
	require.Nil(t, paused.GrantID)
	resumed := start(paused)
	require.NoError(t, processDocket(t.Context(), stale))
	require.NoError(t, processDocket(t.Context(), resumed))
	require.NoError(t, processDocket(t.Context(), resumed))
	d = read()
	require.Equal(t, int32(3), calls.Load())
	require.Equal(t, "ready", d.State)
	require.Equal(t, checkpoint.Plan.Description, d.Plan.Description)
	require.NotEmpty(t, d.Plan.Items[0].Description)
	var notices int64
	require.NoError(t, tx.Table("notifications").Count(&notices).Error)
	require.Equal(t, int64(1), notices)
	command("finishAndDelegate", uuid.New(), d.Revision, nil, 409)
	authorized := command("finishAndDelegate", d.ID, d.Revision, nil, 200)
	require.NotNil(t, authorized.GrantID)
	require.Equal(t, menuScope, authorized.Scope)
	revoked := command("revoke", d.ID, authorized.Revision, authorized.GrantID, 200)
	require.Nil(t, revoked.GrantID)
	require.Equal(t, "finished", revoked.State)
	var ended int64
	require.NoError(t, tx.Table("docket_grants").Where("id = ? AND outcome = 'revoke' AND ended_at IS NOT NULL", *authorized.GrantID).Count(&ended).Error)
	require.Equal(t, int64(1), ended)
	replacement := command("delegate", d.ID, revoked.Revision, nil, 200)
	command("revoke", d.ID, replacement.Revision, authorized.GrantID, 409)
	require.NoError(t, processDocket(t.Context(), docketJob{d.ID, authorized.Revision}))
	var stored vendorDocket
	require.NoError(t, tx.First(&stored, "id = ?", d.ID).Error)
	active, err := stored.ownerActive(tx)
	require.NoError(t, err)
	require.True(t, active)
	require.NoError(t, tx.Exec("UPDATE users SET is_active = false WHERE id = ?", owner).Error)
	active, err = stored.ownerActive(tx)
	require.NoError(t, err)
	require.False(t, active)
	var event models.OutboxEvent
	require.NoError(t, tx.First(&event).Error)
	require.Equal(t, services.SubjectNotificationPush, event.Subject)
	var push services.NotificationEvent
	require.NoError(t, json.Unmarshal([]byte(event.Payload), &push))
	require.Equal(t, owner, push.UserID)
	require.Equal(t, "vendor_setup", push.Data["type"])
	require.NotContains(t, event.Payload, d.ID.String())
	require.NotContains(t, event.Payload, stored.GrantID.String())
	require.NotContains(t, event.Payload, "Soup")
}
