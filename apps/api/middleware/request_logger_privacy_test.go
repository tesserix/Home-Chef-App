package middleware

import (
	"bytes"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"log/slog"
	"net/http/httptest"
	"testing"
)

func TestAnonymousOnboardingLogs(t *testing.T) {
	old := slog.Default()
	defer slog.SetDefault(old)
	var out bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&out, nil)))
	r := gin.New()
	r.Use(RequestID(), RequestLogger())
	r.GET("/:role/onboarding/:id", func(c *gin.Context) { _ = c.Error(errors.New("private-name")); c.Status(422) })
	for _, role := range []string{"customer", "chef", "driver", "admin", "unknown/private-name"} {
		req := httptest.NewRequest("GET", "/"+role+"/onboarding/private-name?code=private-name", nil)
		req.Header.Set("X-Request-ID", "private-name")
		r.ServeHTTP(httptest.NewRecorder(), req)
	}
	require.NotContains(t, out.String(), "private-name")
	require.NotContains(t, out.String(), "192.0.2.1")
	require.Contains(t, out.String(), "422")
}
