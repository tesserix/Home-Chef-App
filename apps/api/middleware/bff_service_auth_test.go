package middleware

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestBFFServiceAuthRequiresFreshHMACWithoutBearerFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key := bytes.Repeat([]byte{9}, 32)
	body := []byte(`{"identity":"new-user"}`)
	id := BFFIdentity{UserID: uuid.NewString(), Email: "fixture@example.test", Role: "customer", Pool: "customer"}
	fallback := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("service authentication must never introspect a bearer token")
	}))
	defer fallback.Close()
	for _, name := range []string{"valid", "unsigned", "stale", "tampered-body", "tampered-role", "cached-marker", "bearer-only", "empty-key"} {
		t.Run(name, func(t *testing.T) {
			cfg := BFFAuthConfig{HMACKey: key, Window: time.Minute, BFFSessionURL: fallback.URL}
			if name == "empty-key" {
				cfg.HMACKey = nil
			}
			r := gin.New()
			r.Use(func(c *gin.Context) {
				if name == "cached-marker" {
					c.Set(ctxBFFResolved, true)
				}
				c.Next()
			})
			r.POST("/service", BFFServiceAuth(cfg), func(c *gin.Context) {
				data, err := io.ReadAll(c.Request.Body)
				require.NoError(t, err)
				require.Equal(t, body, data)
				c.Status(http.StatusAccepted)
			})
			req := httptest.NewRequest(http.MethodPost, "/service", bytes.NewReader(body))
			attachSigned(req, body, key, id, time.Now().Unix())
			switch name {
			case "unsigned", "cached-marker":
				req.Header.Del(HdrSignature)
			case "bearer-only":
				req.Header.Del(HdrSignature)
				req.Header.Set("Authorization", "Bearer fixture-session")
			case "stale":
				attachSigned(req, body, key, id, time.Now().Add(-time.Hour).Unix())
			case "tampered-body":
				req.Body = io.NopCloser(bytes.NewBufferString(`{"identity":"other-user"}`))
			case "tampered-role":
				req.Header.Set(HdrUserRole, "admin")
			}
			response := httptest.NewRecorder()
			r.ServeHTTP(response, req)
			if name == "valid" {
				require.Equal(t, http.StatusAccepted, response.Code)
			} else {
				require.Equal(t, http.StatusUnauthorized, response.Code)
			}
		})
	}
}
