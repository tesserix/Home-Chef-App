package handlers

import (
	"bytes"
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/config"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"github.com/stretchr/testify/require"
)

func TestStripeVaultTenantIsolation(t *testing.T) {
	db := setupPayDB(t)
	require.NoError(t, db.AutoMigrate(&models.StripeCredential{}))
	t.Setenv("APP_SECRET_WRITES_PAUSED", "false")
	t.Setenv("STRIPE_VAULT_KEY", "")
	a, b := uuid.New(), uuid.New()
	key := "rk_test_" + strings.Repeat("x", 32)
	keys := config.StripeCredentials{SecretKey: key}
	save := func(id uuid.UUID) error {
		return services.SaveVendorStripeCredentials(db, id, "AU", "test", "acct_vendor", keys)
	}
	require.Error(t, save(a))
	t.Setenv("STRIPE_VAULT_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	require.NoError(t, save(a))
	var first models.StripeCredential
	require.NoError(t, db.First(&first).Error)
	require.NotContains(t, string(first.Ciphertext), key)
	require.NoError(t, save(a))
	var second models.StripeCredential
	require.NoError(t, db.First(&second).Error)
	require.NotEqual(t, first.Ciphertext, second.Ciphertext)
	status := func(id uuid.UUID, market, mode, account string) (bool, error) {
		return services.VendorStripeConfigured(db, id, market, mode, account)
	}
	ok, err := status(a, "AU", "test", "acct_vendor")
	require.NoError(t, err)
	require.True(t, ok)
	for _, args := range []struct{ id uuid.UUID; country, mode, account string }{
		{b, "AU", "test", "acct_vendor"}, {a, "NZ", "test", "acct_vendor"},
		{a, "AU", "live", "acct_vendor"}, {a, "AU", "test", "acct_other"},
	} {
		ok, err = status(args.id, args.country, args.mode, args.account)
		require.NoError(t, err)
		require.False(t, ok)
	}
	require.Error(t, services.SaveVendorStripeCredentials(db, a, "AU", "live", "acct_vendor", keys))
	require.NoError(t, save(b))
	require.NoError(t, db.Model(&models.StripeCredential{}).Where("scope <> ?", first.Scope).Update("ciphertext", first.Ciphertext).Error)
	_, err = status(b, "AU", "test", "acct_vendor")
	require.Error(t, err)
	t.Setenv("STRIPE_VAULT_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32)))
	_, err = status(a, "AU", "test", "acct_vendor")
	require.Error(t, err)
}

func TestStripeCredentialsOwnerOnlyAndWriteOnly(t *testing.T) {
	db := setupPayDB(t)
	require.NoError(t, db.AutoMigrate(&models.StripeCredential{}))
	t.Setenv("APP_SECRET_WRITES_PAUSED", "false")
	t.Setenv("STRIPE_VAULT_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	owner := payUser(t, db, "chef")
	chef := payChef(t, db, owner)
	require.NoError(t, db.Exec("UPDATE chef_profiles SET payout_country='AU', mode='test', stripe_account_id='acct_vendor' WHERE id=?", chef).Error)
	h := &StripeConnectHandler{}
	call := func(actor uuid.UUID, method, body string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("userID", actor)
		c.Set("kitchenProfileUser", owner)
		c.Request = httptest.NewRequest(method, "/chef/stripe/credentials", strings.NewReader(body))
		h.StripeCredentials(c)
		require.NotContains(t, w.Body.String(), "rk_test_")
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		return w.Code
	}
	require.Equal(t, 403, call(uuid.New(), "PUT", "{}"))
	require.Equal(t, 403, call(uuid.New(), "GET", ""))
	require.Equal(t, 400, call(owner, "PUT", `{"chefId":"other","secretKey":"rk_test_bad"}`))
	require.Equal(t, 200, call(owner, "GET", ""))
}

func TestStripePlatformCredentialIsolation(t *testing.T) {
	db := setupPayDB(t)
	require.NoError(t, db.AutoMigrate(&models.StripeCredential{}))
	t.Setenv("APP_SECRET_WRITES_PAUSED", "false")
	t.Setenv("STRIPE_VAULT_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32)))
	services.InvalidateStripe()
	t.Cleanup(services.InvalidateStripe)
	keys := config.StripeCredentials{SecretKey: "sk_test_fixture", PublishableKey: "pk_test_fixture", WebhookSecret: "whsec_fixture"}
	require.Error(t, services.SavePlatformStripeCredentials(db, "AU", "live", keys))
	require.NoError(t, services.SavePlatformStripeCredentials(db, "AU", "test", keys))
	client := services.GetStripeFor("test", "AU")
	require.NotNil(t, client)
	require.Equal(t, keys.PublishableKey, client.GetPublishableKey())
	require.True(t, client.HasWebhookSecret())
	t.Setenv("APP_SECRET_WRITES_PAUSED", "true")
	require.Error(t, services.SavePlatformStripeCredentials(db, "AU", "test", keys))
}
