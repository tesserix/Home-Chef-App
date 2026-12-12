package routes

import (
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"net/http/httptest"
	"testing"
)

func TestDriverRoutesRequireAuthenticatedDriver(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, path := range []string{"/api/v1/driver/onboarding/personal", "/api/v1/delivery/stripe/connect", "/api/v1/delivery/earnings"} {
		r := gin.New()
		registerDriverSelfService(r.Group("/api/v1"), func(c *gin.Context) { c.AbortWithStatus(401) })
		method := "POST"
		if path == "/api/v1/delivery/earnings" {
			method = "GET"
		}
		response := httptest.NewRecorder()
		r.ServeHTTP(response, httptest.NewRequest(method, path, nil))
		require.Equal(t, 401, response.Code, path)
	}
}
