package services

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestTargetedPushSmoke(t *testing.T) {
	dsn := os.Getenv("PUSH_TEST_POSTGRES")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	t.Setenv("PUSH_VAULT_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)))
	db, err := gorm.Open(postgres.Open(dsn))
	require.NoError(t, err)
	tx := db.Begin()
	defer tx.Rollback()
	require.NoError(t, tx.Exec("CREATE TEMP TABLE users (id uuid, email text, auth_pool text, is_active boolean, deleted_at timestamp)").Error)
	require.NoError(t, tx.Exec("CREATE TEMP TABLE user_devices (user_id uuid, device_id text, app text, fcm_token text, last_seen_at timestamp, revoked_at timestamp)").Error)

	const email = "tester@example.org"
	target := fmt.Sprintf("%x", sha256.Sum256([]byte(email)))
	add := func(address, pool, app, token string, active, revoked bool, age int) {
		id := uuid.New()
		sealed, err := sealDeviceToken(id, token, token)
		require.NoError(t, err)
		require.NoError(t, tx.Exec("INSERT INTO users VALUES (?, ?, ?, ?, NULL)", id, address, pool, active).Error)
		require.NoError(t, tx.Exec("INSERT INTO user_devices VALUES (?, ?, ?, ?, now() - ? * interval '1 minute', CASE WHEN ? THEN now() END)", id, token, app, sealed, age, revoked).Error)
	}
	add("other@example.org", "customer", "customer", "other", true, false, 0)
	add(email, "internal", "vendor", "admin", true, false, 0)
	add(email, "business", "vendor", "disabled", false, false, 0)
	add(email, "customer", "customer", "revoked", true, true, 0)
	send := func(token, app string) error {
		t.Fatal("unexpected send")
		return nil
	}
	require.Error(t, sendPushSmoke(tx, target, "vendor", send))
	require.Error(t, sendPushSmoke(tx, target, "customer", send))
	add(email, "customer", "customer", "older-device", true, false, 5)
	add("Tester@example.org", "business", "vendor", "vendor-device", true, false, 1)
	add(email, "customer", "customer", "customer-device", true, false, 1)
	require.Error(t, sendPushSmoke(tx, target, "admin", send))
	var sent []string
	rejected := errors.New("provider rejected")
	send = func(token, app string) error {
		sent = append(sent, app+"/"+token)
		if app == "vendor" {
			return rejected
		}
		return nil
	}
	require.ErrorIs(t, sendPushSmoke(tx, target, "vendor", send), rejected)
	require.NoError(t, sendPushSmoke(tx, target, "customer", send))
	require.Equal(t, []string{"vendor/vendor-device", "customer/customer-device"}, sent)
}
