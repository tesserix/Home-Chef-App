package handlers

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
)

func TestRegionalSignedInReviewFlow(t *testing.T) {
	db := regionalDriverDB(t)
	require.True(t, db.Migrator().HasTable(&models.ContentReport{}))
	owner, customer, viewer := uuid.New(), uuid.New(), uuid.New()
	chef, order := uuid.New(), uuid.New()
	for id, role := range map[uuid.UUID]string{owner: "chef", customer: "customer", viewer: "customer"} {
		require.NoError(t, db.Exec("INSERT INTO users (id,email,first_name,last_name,role) VALUES (?,?,'Review','Fixture',?)", id, id.String()+"@example.test", role).Error)
	}
	require.NoError(t, db.Exec("INSERT INTO chef_profiles(id,user_id,business_name,is_active,is_verified,payout_country,timezone) VALUES (?,?,?,true,true,'AU','Australia/Melbourne')", chef, owner, chef.String()).Error)
	require.NoError(t, db.Exec("INSERT INTO orders(id,order_number,customer_id,chef_id,status,subtotal,total) VALUES (?,?,?,?,'delivered',14,14)", order, order.String(), customer, chef).Error)
	t.Cleanup(func() {
		db.Exec("DELETE FROM user_blocks WHERE blocker_id=?", viewer)
		db.Exec("DELETE FROM reviews WHERE order_id=?", order)
		db.Exec("DELETE FROM orders WHERE id=?", order)
		db.Exec("DELETE FROM chef_profiles WHERE id=?", chef)
		db.Exec("DELETE FROM users WHERE id IN ?", []uuid.UUID{owner, customer, viewer})
	})

	kitchen, admin := &ChefHandler{}, &AdminHandler{}
	request := func(user uuid.UUID, handler gin.HandlerFunc, param, id string, status int) string {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("userID", user)
		c.Params = gin.Params{{Key: param, Value: id}}
		switch param {
		case "create":
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			require.NoError(t, form.WriteField("orderId", order.String()))
			require.NoError(t, form.WriteField("overallRating", "4"))
			require.NoError(t, form.WriteField("comment", "Fixture dinner"))
			require.NoError(t, form.Close())
			c.Request = httptest.NewRequest("POST", "/reviews", &body)
			c.Request.Header.Set("Content-Type", form.FormDataContentType())
		case "reviewId":
			c.Request = httptest.NewRequest("POST", "/reply", strings.NewReader(`{"response":"Fixture reply"}`))
			c.Request.Header.Set("Content-Type", "application/json")
		default:
			c.Request = httptest.NewRequest("GET", "/reviews", nil)
		}
		handler(c)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	public := func() string { return request(viewer, kitchen.GetChefReviews, "id", chef.String(), 200) }
	require.Contains(t, public(), `"data":[]`)
	create := NewReviewHandler().CreateReview
	request(viewer, create, "create", "", 404)
	var posted models.ReviewResponse
	require.NoError(t, json.Unmarshal([]byte(request(customer, create, "create", "", 201)), &posted))
	request(customer, create, "create", "", 409)
	require.Contains(t, public(), "Fixture dinner")
	require.Contains(t, request(owner, kitchen.GetChefReviewsForDashboard, "", "", 200), "Fixture dinner")
	require.Contains(t, request(viewer, admin.AdminListReviews, "", "", 200), "Fixture dinner")
	var review models.Review
	require.NoError(t, db.First(&review, "order_id=?", order).Error)
	request(owner, kitchen.ReplyToReview, "reviewId", review.ID.String(), 200)
	require.Contains(t, public(), "Fixture reply")
	require.NoError(t, db.Create(&models.UserBlock{BlockerID: viewer, BlockedID: customer}).Error)
	require.NotContains(t, public(), "Fixture dinner")
	require.Contains(t, request(owner, kitchen.GetChefReviews, "id", chef.String(), 200), "Fixture reply")
	request(viewer, admin.AdminHideReview, "id", review.ID.String(), 200)
	require.NotContains(t, request(owner, kitchen.GetChefReviews, "id", chef.String(), 200), "Fixture dinner")
}
