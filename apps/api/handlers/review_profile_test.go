package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/homechef/api/models"
)

func TestReviewProfile(t *testing.T) {
	db := setupApprovalDB(t)
	for _, col := range []string{"description", "address_line1", "address_line2", "city", "state", "postal_code", "slug", "latitude", "longitude"} {
		require.NoError(t, db.Exec("ALTER TABLE chef_profiles ADD COLUMN " + col + " TEXT").Error)
	}
	owner := apprUser(t, db, "chef")
	chef := apprChef(t, db, owner, false)
	approval := apprRequest(t, db, chef, owner, models.ApprovalKitchenOnboarding, models.ApprovalPending)
	call := func(actor uuid.UUID, method, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("userID", actor)
		c.Request = httptest.NewRequest(method, "/", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		if method == http.MethodGet {
			NewUploadHandler().GetOnboardingStatus(c)
		} else {
			NewUploadHandler().UpdateReviewProfile(c)
		}
		return w
	}
	expired := time.Now().AddDate(0, 0, -2)
	apprDoc(t, db, chef, models.DocStatusVerified, &expired)
	require.NoError(t, db.Exec("UPDATE chef_profiles SET payout_country = 'AU' WHERE id = ?", chef).Error)
	status := call(owner, http.MethodGet, "")
	require.Contains(t, status.Body.String(), `"country":"AU"`)
	require.Contains(t, status.Body.String(), `"requiredDocsMissing":["id_proof","address_proof","food_safety_cert"]`)
	require.NoError(t, db.Exec("UPDATE chef_profiles SET payout_country = 'IN' WHERE id = ?", chef).Error)
	apprRequiredDocs(t, db, chef)
	require.NoError(t, db.Exec("UPDATE chef_documents SET status = 'rejected' WHERE type = 'id_proof'").Error)
	require.Contains(t, call(owner, http.MethodGet, "").Body.String(), `"requiredDocsMissing":["id_proof"]`)
	body := `{"businessName":"Sun Kitchen","description":"Home cooking with seasonal vegetables and freshly baked bread","addressLine1":"1 Road","city":"Pune","state":"Maharashtra","postalCode":"411001","isVerified":true}`
	require.NotEqual(t, 200, call(uuid.New(), http.MethodPut, body).Code)
	require.Equal(t, 400, call(owner, http.MethodPut, strings.Replace(body, "411001", "123", 1)).Code)
	result := call(owner, http.MethodPut, body)
	require.Equal(t, 200, result.Code, result.Body.String())
	var profile models.ChefProfile
	require.NoError(t, db.First(&profile, "id = ?", chef).Error)
	require.Equal(t, "Sun Kitchen", profile.BusinessName)
	require.Equal(t, "Pune", profile.City)
	require.False(t, profile.IsVerified)
	var requests []models.ApprovalRequest
	require.NoError(t, db.Find(&requests).Error)
	require.Len(t, requests, 1)
	require.Equal(t, approval, requests[0].ID)
	require.Equal(t, models.ApprovalPending, requests[0].Status)
	require.NoError(t, db.Exec("UPDATE approval_requests SET status = 'approved' WHERE id = ?", approval).Error)
	require.Equal(t, 409, call(owner, http.MethodPut, body).Code)
}
