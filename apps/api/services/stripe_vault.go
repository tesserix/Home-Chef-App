package services

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/homechef/api/config"
	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errStripeVault = errors.New("Stripe credential storage unavailable")

func stripeVault() (cipher.AEAD, error) {
	key, err := base64.StdEncoding.DecodeString(os.Getenv("STRIPE_VAULT_KEY"))
	if err != nil || len(key) != 32 {
		return nil, errStripeVault
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errStripeVault
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func readStripeBundle(db *gorm.DB, scope string) (config.StripeCredentials, bool, error) {
	var bundle config.StripeCredentials
	box, err := stripeVault()
	if err != nil || db == nil {
		return bundle, false, errStripeVault
	}
	var row models.StripeCredential
	err = db.Where("scope = ?", scope).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return bundle, false, nil
	}
	if err != nil {
		return bundle, false, errStripeVault
	}
	data, err := box.Open(nil, nil, row.Ciphertext, []byte(scope))
	if err != nil || json.Unmarshal(data, &bundle) != nil {
		return config.StripeCredentials{}, false, errStripeVault
	}
	return bundle, true, nil
}

func writeStripeBundle(db *gorm.DB, scope, mode string, keys config.StripeCredentials) error {
	if SecretWritesPaused() || db == nil || (mode != "test" && mode != "live") ||
		(!strings.HasPrefix(keys.SecretKey, "rk_"+mode+"_") && !strings.HasPrefix(keys.SecretKey, "sk_"+mode+"_")) ||
		(keys.PublishableKey != "" && !strings.HasPrefix(keys.PublishableKey, "pk_"+mode+"_")) ||
		(keys.WebhookSecret != "" && !strings.HasPrefix(keys.WebhookSecret, "whsec_")) {
		return errStripeVault
	}
	box, err := stripeVault()
	if err != nil {
		return errStripeVault
	}
	data, err := json.Marshal(keys)
	if err != nil {
		return errStripeVault
	}
	row := models.StripeCredential{Scope: scope, Ciphertext: box.Seal(nil, nil, data, []byte(scope))}
	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "scope"}},
		DoUpdates: clause.AssignmentColumns([]string{"ciphertext", "updated_at"}),
	}).Create(&row).Error
}

func vendorStripeScope(id uuid.UUID, country, mode, account string) string {
	return strings.Join([]string{"stripe/v1/vendor", id.String(), country, mode, account}, "/")
}

func VendorStripeConfigured(db *gorm.DB, id uuid.UUID, country, mode, account string) (bool, error) {
	_, found, err := readStripeBundle(db, vendorStripeScope(id, country, mode, account))
	return found, err
}

func SaveVendorStripeCredentials(db *gorm.DB, id uuid.UUID, country, mode, account string, keys config.StripeCredentials) error {
	if id == uuid.Nil || (country != "AU" && country != "NZ") || !strings.HasPrefix(account, "acct_") ||
		!strings.HasPrefix(keys.SecretKey, "rk_") {
		return errStripeVault
	}
	return writeStripeBundle(db, vendorStripeScope(id, country, mode, account), mode, keys)
}

// Never substitute a vendor key for the platform's Connect charge credentials.
func VerifyVendorStripeAccount(ctx context.Context, key, account, country string) bool {
	client := StripeClient{secretKey: key}
	body, err := client.doFormRequestContext(ctx, http.MethodGet, "/account", nil, "")
	var actual StripeConnectAccountResponse
	return err == nil && json.Unmarshal(body, &actual) == nil && actual.ID == account && actual.Country == country
}

func platformStripeScope(country, mode string) string {
	return "stripe/v1/platform/" + country + "/" + mode
}

func SavePlatformStripeCredentials(db *gorm.DB, country, mode string, keys config.StripeCredentials) error {
	if keys.PublishableKey == "" || keys.WebhookSecret == "" {
		return errStripeVault
	}
	return writeStripeBundle(db, platformStripeScope(country, mode), mode, keys)
}

func platformStripeBundle(ctx context.Context, mode string, countries ...string) (config.StripeCredentials, bool, error) {
	if os.Getenv("STRIPE_VAULT_KEY") == "" {
		return config.StripeCredentials{}, false, nil
	}
	if database.DB == nil {
		return config.StripeCredentials{}, false, errStripeVault
	}
	var country string
	if len(countries) > 0 {
		country = strings.ToUpper(countries[0])
	}
	return readStripeBundle(database.DB.WithContext(ctx), platformStripeScope(country, mode))
}

// Run after the existing provider retention and open-money checks. Database
// retention must also work in AWS deployments without the legacy secret store.
func purgeStripeVault(db *gorm.DB, country string, cutoff time.Time) error {
	if country != "AU" && country != "NZ" {
		return errStripeVault
	}
	if !db.Migrator().HasTable(&models.StripeCredential{}) {
		return nil
	}
	if SecretWritesPaused() {
		return ErrSecretWritesPaused
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var state models.PaymentProviderState
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("country = ? AND provider = ? AND state = ? AND disabled_at <= ?", country, "stripe", models.PaymentProviderDisabled, cutoff).
			First(&state).Error; err != nil {
			return err
		}
		platform := []string{platformStripeScope(country, "test"), platformStripeScope(country, "live")}
		return tx.Where("scope IN ? OR scope LIKE ?", platform, "stripe/v1/vendor/%/"+country+"/%").
			Delete(&models.StripeCredential{}).Error
	})
}
