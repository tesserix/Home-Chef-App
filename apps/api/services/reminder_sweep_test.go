package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
)

func reminderDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	createTablesFor(t, db, &models.Order{}, &models.ChefProfile{}, &models.PlatformSettings{}, &models.OutboxEvent{})
	require.NoError(t, db.AutoMigrate(&models.ReminderClaim{}, &models.SLATimer{}))
	prev := database.DB
	database.DB = db
	InvalidatePlatformPolicy()
	t.Cleanup(func() { database.DB = prev; InvalidatePlatformPolicy() })
	return db
}

func seedReminderOrder(t *testing.T, db *gorm.DB, columns map[string]any) string {
	t.Helper()
	id := uuid.NewString()
	row := map[string]any{"id": id, "customer_id": uuid.NewString(), "chef_id": uuid.NewString(), "order_number": "HC1"}
	for k, v := range columns {
		row[k] = v
	}
	require.NoError(t, db.Table("orders").Create(row).Error)
	return id
}

func TestConfirmReminders_SendOncePerDueSlotAndStopAtTheCap(t *testing.T) {
	db := reminderDB(t)
	now := time.Now()
	seedReminderOrder(t, db, map[string]any{"status": "delivered", "delivered_at": now.Add(-11 * time.Minute),
		"payout_hold_status": string(models.PayoutHoldAwaitingConfirmation)})

	sweepConfirmReminders(context.Background(), db, now)
	sweepConfirmReminders(context.Background(), db, now.Add(time.Minute))
	require.Equal(t, 1, countOutbox(t, db, SubjectOrderConfirmReminder))

	for _, after := range []time.Duration{10, 20, 30, 40} {
		sweepConfirmReminders(context.Background(), db, now.Add(after*time.Minute))
	}
	require.Equal(t, 3, countOutbox(t, db, SubjectOrderConfirmReminder))
}

func TestConfirmReminders_IgnoreNotYetDueAndOldOrders(t *testing.T) {
	db := reminderDB(t)
	now := time.Now()
	for _, age := range []time.Duration{2 * time.Minute, 48 * time.Hour} {
		seedReminderOrder(t, db, map[string]any{"status": "delivered", "delivered_at": now.Add(-age),
			"payout_hold_status": string(models.PayoutHoldAwaitingConfirmation)})
	}

	sweepConfirmReminders(context.Background(), db, now)

	require.Zero(t, countOutbox(t, db, SubjectOrderConfirmReminder))
}

func TestPickupReminders_RemindThenEscalateOnce(t *testing.T) {
	db := reminderDB(t)
	now := time.Now()
	chefID, userID := uuid.NewString(), uuid.NewString()
	require.NoError(t, db.Table("chef_profiles").Create(map[string]any{"id": chefID, "user_id": userID}).Error)
	seedReminderOrder(t, db, map[string]any{"status": "ready", "fulfillment_type": string(models.FulfillmentPickup),
		"chef_id": chefID, "prepared_at": now.Add(-21 * time.Minute)})

	sweepPickupReminders(context.Background(), db, now)
	sweepPickupReminders(context.Background(), db, now)
	require.Equal(t, 1, countOutbox(t, db, SubjectOrderPickupReminder))
	require.Zero(t, countOutbox(t, db, SubjectOrderPickupUncollected))

	sweepPickupReminders(context.Background(), db, now.Add(60*time.Minute))
	sweepPickupReminders(context.Background(), db, now.Add(61*time.Minute))
	require.Equal(t, 1, countOutbox(t, db, SubjectOrderPickupUncollected))
}

func TestPickupReady_NoticeIsSentOnce(t *testing.T) {
	db := reminderDB(t)
	id := seedReminderOrder(t, db, map[string]any{"status": "ready", "fulfillment_type": string(models.FulfillmentPickup)})

	require.NoError(t, AnnouncePickupReady(db, uuid.MustParse(id)))
	require.NoError(t, AnnouncePickupReady(db, uuid.MustParse(id)))

	require.Equal(t, 1, countOutbox(t, db, SubjectOrderReadyForPickup))
}

func TestPickupMessages_StopWhenAdminTurnsThemOff(t *testing.T) {
	db := reminderDB(t)
	policy := DefaultPlatformPolicy()
	policy.PickupReadyFlowEnabled = false
	require.NoError(t, SavePlatformPolicy(policy, nil))
	now := time.Now()
	id := seedReminderOrder(t, db, map[string]any{"status": "ready", "fulfillment_type": string(models.FulfillmentPickup),
		"prepared_at": now.Add(-21 * time.Minute)})

	require.NoError(t, AnnouncePickupReady(db, uuid.MustParse(id)))
	sweepPickupReminders(context.Background(), db, now)

	require.Zero(t, countOutbox(t, db, SubjectOrderReadyForPickup))
	require.Zero(t, countOutbox(t, db, SubjectOrderPickupReminder))
}

type supportSpy struct {
	notices []string
	tickets int
	fail    bool
}

func spySupport(t *testing.T) *supportSpy {
	t.Helper()
	spy := &supportSpy{}
	prevNotify, prevTicket := supportNotify, supportTicket
	supportNotify = func(_ context.Context, n SupportQueueNotice) error {
		if spy.fail {
			return errors.New("mail down")
		}
		spy.notices = append(spy.notices, n.Kind)
		return nil
	}
	supportTicket = func(context.Context, SupportQueueTicketInput) error { spy.tickets++; return nil }
	t.Cleanup(func() { supportNotify, supportTicket = prevNotify, prevTicket })
	return spy
}

func supportEvent(t *testing.T, event string) {
	t.Helper()
	require.NoError(t, handleOttoQueueEvent(context.Background(), "otto.support.homechef."+event,
		[]byte(`{"event":"`+event+`","conversation_id":"c1","tenant_id":"homechef"}`)))
}

func TestSupportQueue_UnansweredChatIsRemindedThenTicketed(t *testing.T) {
	db := reminderDB(t)
	spy := spySupport(t)
	supportEvent(t, "created")
	supportEvent(t, "created")
	now := time.Now()

	sweepSupportQueue(context.Background(), db, now.Add(4*time.Minute))
	sweepSupportQueue(context.Background(), db, now.Add(5*time.Minute))
	sweepSupportQueue(context.Background(), db, now.Add(11*time.Minute))
	sweepSupportQueue(context.Background(), db, now.Add(12*time.Minute))

	require.Equal(t, []string{SupportNoticeWaiting, SupportNoticeReminder, SupportNoticeUnattended}, spy.notices)
	require.Equal(t, 1, spy.tickets)
}

func TestSupportQueue_AcceptedChatStopsAndFailedSendRetries(t *testing.T) {
	db := reminderDB(t)
	spy := spySupport(t)
	supportEvent(t, "created")

	spy.fail = true
	sweepSupportQueue(context.Background(), db, time.Now().Add(4*time.Minute))
	spy.fail = false
	sweepSupportQueue(context.Background(), db, time.Now().Add(5*time.Minute))
	require.Equal(t, []string{SupportNoticeWaiting, SupportNoticeReminder}, spy.notices)

	supportEvent(t, "accepted")
	sweepSupportQueue(context.Background(), db, time.Now().Add(11*time.Minute))
	require.Zero(t, spy.tickets)
}

func spyFssai(t *testing.T) *[]string {
	t.Helper()
	var kinds []string
	prev := fssaiNotify
	fssaiNotify = func(_ context.Context, n FssaiNotice) error { kinds = append(kinds, n.Kind); return nil }
	t.Cleanup(func() { fssaiNotify = prev })
	return &kinds
}

func fssaiEvent(t *testing.T, status string, awaitingChef string) {
	t.Helper()
	require.NoError(t, handleFssaiRequestEvent(context.Background(), "fssai.request."+status,
		[]byte(`{"user_id":"u1","data":{"requestId":"r1","status":"`+status+`","awaitingChef":`+awaitingChef+`}}`)))
}

func TestFssaiSLA_StaffAreNudgedAtOneAndThreeDays(t *testing.T) {
	db := reminderDB(t)
	kinds := spyFssai(t)
	fssaiEvent(t, models.FssaiSubmitted, "false")

	for _, h := range []time.Duration{23, 25, 26, 73, 200} {
		sweepFssaiSLA(context.Background(), db, time.Now().Add(h*time.Hour))
	}

	require.Equal(t, []string{FssaiNoticeUnworked, FssaiNoticeStalled}, *kinds)
}

func TestFssaiSLA_ChefIsChasedThreeTimesAndClosedRequestsStop(t *testing.T) {
	db := reminderDB(t)
	kinds := spyFssai(t)
	fssaiEvent(t, models.FssaiSubmitted, "false")
	fssaiEvent(t, "info_required", "true")

	for _, h := range []time.Duration{49, 97, 145, 193, 241} {
		sweepFssaiSLA(context.Background(), db, time.Now().Add(h*time.Hour))
	}
	require.Equal(t, []string{FssaiNoticeChefChase, FssaiNoticeChefChase, FssaiNoticeChefChase}, *kinds)

	fssaiEvent(t, "issued", "false")
	sweepFssaiSLA(context.Background(), db, time.Now().Add(300*time.Hour))
	require.Len(t, *kinds, 3)
}
