package routes

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/homechef/api/config"
	"github.com/homechef/api/database"
	"github.com/homechef/api/middleware"
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestInternalUsersCognitoBootstrapPostgres(t *testing.T) {
	dsn := os.Getenv("HOMECHEF_INITIAL_SCHEMA_TEST_DSN")
	if dsn == "" {
		t.Skip("owned disposable PostgreSQL fixture required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true})
	require.NoError(t, err)
	oldDB, oldConfig := database.DB, config.AppConfig
	key := bytes.Repeat([]byte{7}, 32)
	database.DB = db
	config.AppConfig = &config.Config{Environment: "production", BFFInternalHMACKey: key, BFFAuthTSWindow: time.Minute}
	t.Cleanup(func() {
		database.DB = oldDB
		config.AppConfig = oldConfig
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, database.Migrate())
	router := SetupRouter()
	subject := uuid.NewString()
	email := "bootstrap@example.test"
	body, err := json.Marshal(map[string]any{"provider": "cognito:customer", "subject": subject, "auth_pool": "customer", "email": email, "name": "Fixture Customer", "role": "customer", "email_verified": true})
	require.NoError(t, err)
	request := func(valid bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/internal/users/upsert", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if valid {
			ts := strconv.FormatInt(time.Now().Unix(), 10)
			sum := sha256.Sum256(body)
			mac := hmac.New(sha256.New, key)
			_, err := fmt.Fprintf(mac, "%s\n%s\n%s\n%s\n%s\n%s\n%s\n%s", r.Method, r.URL.Path, hex.EncodeToString(sum[:]), ts, subject, email, "customer", "customer")
			require.NoError(t, err)
			r.Header.Set(middleware.HdrSignature, hex.EncodeToString(mac.Sum(nil)))
			r.Header.Set(middleware.HdrAuthTs, ts)
			r.Header.Set(middleware.HdrUserID, subject)
			r.Header.Set(middleware.HdrUserEmail, email)
			r.Header.Set(middleware.HdrUserRole, "customer")
			r.Header.Set(middleware.HdrAuthPool, "customer")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	rejected := request(false)
	require.Equal(t, http.StatusUnauthorized, rejected.Code)
	accepted := request(true)
	require.Equal(t, http.StatusOK, accepted.Code, accepted.Body.String())
	var user models.User
	require.NoError(t, db.Where("email = ? AND auth_pool = ?", email, "customer").First(&user).Error)
	require.NotEqual(t, uuid.Nil, user.ID)
	require.NotEqual(t, subject, user.ID.String())
	var identity models.UserIdentity
	require.NoError(t, db.Where("provider = ? AND subject = ?", "cognito:customer", subject).First(&identity).Error)
	require.Equal(t, user.ID, identity.UserID)
	repeated := request(true)
	require.Equal(t, http.StatusOK, repeated.Code, repeated.Body.String())
	var count int64
	require.NoError(t, db.Model(&models.User{}).Where("email = ?", email).Count(&count).Error)
	require.EqualValues(t, 1, count)
}
