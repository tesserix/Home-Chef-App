package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"github.com/stretchr/testify/require"
	"github.com/lib/pq"
)

func TestWeeklyMenuDates(t *testing.T) {
	require.False(t, validMenuDates([]string{"2026-02-29"}))
	require.False(t, validMenuDates([]string{"2026-12-30", "2026-12-30"}))
	require.True(t, validMenuDates([]string{"2026-12-30"}))
	day := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	dish := models.MenuItem{}
	require.True(t, dish.OfferedOn(day))
	dish.AvailableDays = pq.Int64Array{4}
	require.False(t, dish.OfferedOn(day))
	dish.AvailableDates = pq.StringArray{"2026-12-30"}
	require.True(t, dish.OfferedOn(day))
	require.False(t, dish.OfferedOn(day.AddDate(0, 0, 1)))
}

func TestRegionalWeeklyMenu(t *testing.T) {
	db := regionalDriverDB(t)
	user := regionalDriverUser(t, db)
	chef := uuid.New()
	loc, err := time.LoadLocation("Australia/Melbourne")
	require.NoError(t, err)
	day := services.CapacityDay(time.Now(), loc).AddDate(0, 0, 9)
	require.NoError(t, db.Exec("INSERT INTO chef_profiles(id,user_id,business_name,is_active,is_verified,timezone) VALUES (?,?,?,true,true,?)", chef, user, chef.String(), loc.String()).Error)
	t.Cleanup(func() {
		db.Exec("DELETE FROM menu_items WHERE chef_id=?", chef)
		db.Exec("DELETE FROM chef_profiles WHERE id=?", chef)
	})
	for i, name := range []string{"Thali", "Curry", "Pending"} {
		require.NoError(t, db.Exec("INSERT INTO menu_items(id,chef_id,name,price,is_available,is_approved,available_dates) VALUES (?,?,?,10,true,?,?)", uuid.New(), chef, name, i != 2, pq.StringArray{day.AddDate(0, 0, i).Format(time.DateOnly)}).Error)
	}
	router := gin.New()
	router.GET("/chefs/:id/menu", (&ChefHandler{}).GetChefMenu)
	for _, offset := range []int{0, 1, 6} {
		date := day.AddDate(0, 0, offset).Format(time.DateOnly)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/chefs/"+chef.String()+"/menu?date="+date, nil))
		if offset == 6 {
			require.Equal(t, 400, w.Code)
			continue
		}
		require.Equal(t, 200, w.Code, w.Body.String())
		var body struct {
			Items []models.MenuItemResponse
			ServiceDate string
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		require.Equal(t, date, body.ServiceDate)
		require.Len(t, body.Items, 2)
		for _, item := range body.Items {
			require.NotEqual(t, "Pending", item.Name)
			require.Equal(t, item.AvailableDates[0] == date, item.IsAvailable)
		}
	}
}
