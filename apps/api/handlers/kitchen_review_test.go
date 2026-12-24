package handlers

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
)

func TestKitchenCheckpoints(t *testing.T) {
	db, user, chef := setupRemindDB(t)
	require.NoError(t, db.Exec("ALTER TABLE users ADD COLUMN deleted_at datetime").Error)
	require.NoError(t, db.Exec("ALTER TABLE notifications ADD COLUMN data text").Error)
	require.NoError(t, db.Exec("ALTER TABLE notifications ADD COLUMN read_at datetime").Error)
	id := seedApproval(t, db, chef, "pending", time.Hour, 0, -1)
	require.NoError(t, db.Exec("UPDATE approval_requests SET type=?, submitted_by_id=? WHERE id=?", models.ApprovalKitchenOnboarding, user, id).Error)
	require.NoError(t, db.Exec("INSERT INTO users (id,role) VALUES (?,?)", uuid.New(), models.RoleAdmin).Error)
	a := loadApproval(t, db, id)
	start := a.CreatedAt
	require.Error(t, services.RemindKitchen(db, id, user, start.Add(8*time.Hour-time.Second)))
	require.Error(t, services.RemindKitchen(db, id, uuid.New(), start.Add(8*time.Hour)))
	for i, hour := range []int{8, 12, 18, 28} {
		now := start.Add(time.Duration(hour)*time.Hour)
		for range 2 {
			require.NoError(t, services.SweepKitchenReviews(db, now))
		}
		require.NoError(t, services.RemindKitchen(db, id, user, now))
		require.Error(t, services.RemindKitchen(db, id, user, now.Add(time.Minute)))
		var count int64
		require.NoError(t, db.Model(&models.Notification{}).Count(&count).Error)
		require.Equal(t, int64(2*(i+1)), count)
	}
	a = loadApproval(t, db, id)
	require.NotNil(t, a.EscalatedAt)
	require.Equal(t, "urgent", a.Priority)
	require.NoError(t, db.Exec("UPDATE approval_requests SET status='approved', reminder_count=0,last_reminded_at=NULL").Error)
	require.NoError(t, services.SweepKitchenReviews(db, start.Add(32*time.Hour)))
	require.Error(t, services.RemindKitchen(db, id, user, start.Add(32*time.Hour)))
	require.Zero(t, loadApproval(t, db, id).ReminderCount)
}
