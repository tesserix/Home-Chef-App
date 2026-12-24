package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPublicConfigPlatformFeeFollowsChefMarket(t *testing.T) {
	db := setupPayDB(t)
	chef := payChef(t, db, payUser(t, db, "chef"))
	require.NoError(t, db.Exec(`UPDATE chef_profiles SET payout_country = 'AU' WHERE id = ?`, chef.String()).Error)
	get := func(query string) string {
		gin.SetMode(gin.TestMode)
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/platform/config"+query, nil)
		(&PlatformHandler{}).GetPublicConfig(c)
		return w.Body.String()
	}

	require.Contains(t, get("?chefId="+chef.String()), `"platformFeePercent":2.99`)
	require.Contains(t, get(""), `"platformFeePercent":4.99`)
}
