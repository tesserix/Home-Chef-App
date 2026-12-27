package services

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/homechef/api/models"
)

const devicePrefix = "push:v1:"
const senderScope = "push/v1/firebase"

var errPushVault = errors.New("push credential vault unavailable")

func pushKey(purpose string) ([]byte, error) {
	root, err := base64.StdEncoding.DecodeString(os.Getenv("PUSH_VAULT_KEY"))
	if err != nil || len(root) != 32 {
		return nil, errPushVault
	}
	return hkdf.Key(sha256.New, root, nil, "fe3dr/push/v1/"+purpose, 32)
}

func pushBox(purpose string) (cipher.AEAD, error) {
	key, err := pushKey(purpose)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, errPushVault
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Bootstrap is insert-only. A restart or incorrect key must never replace an
// existing sender. Always read and authenticate the persisted row before use.
func storedSender(db *gorm.DB, bootstrap []byte) ([]byte, error) {
	box, err := pushBox("sender")
	if err != nil || db == nil {
		return nil, errPushVault
	}
	if len(bootstrap) > 0 {
		row := models.PushCredential{Scope: senderScope, Ciphertext: box.Seal(nil, nil, bootstrap, []byte(senderScope))}
		if db.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error != nil {
			return nil, errPushVault
		}
	}
	var row models.PushCredential
	if db.Where("scope = ?", senderScope).Take(&row).Error != nil {
		return nil, errPushVault
	}
	raw, err := box.Open(nil, nil, row.Ciphertext, []byte(senderScope))
	if err != nil {
		return nil, errPushVault
	}
	return raw, nil
}

// The keyed lookup prefix permits account reassignment and invalid-token
// pruning without storing a plaintext index or making encryption deterministic.
func deviceLookup(token string) (string, error) {
	key, err := pushKey("lookup")
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(token))
	return devicePrefix + hex.EncodeToString(mac.Sum(nil)) + ":", nil
}

func protectPush() bool {
	return os.Getenv("PUSH_VAULT_KEY") != "" || os.Getenv("ENVIRONMENT") == "production"
}

func sealDeviceToken(user uuid.UUID, device, token string) (string, error) {
	if token == "" || !protectPush() {
		return token, nil
	}
	prefix, err := deviceLookup(token)
	if err != nil {
		return "", err
	}
	box, err := pushBox("device")
	if err != nil {
		return "", err
	}
	data := box.Seal(nil, nil, []byte(token), []byte(prefix+user.String()+"/"+device))
	return prefix + base64.RawStdEncoding.EncodeToString(data), nil
}

func openDeviceToken(user uuid.UUID, device, stored string) (string, error) {
	if !strings.HasPrefix(stored, devicePrefix) {
		if protectPush() {
			return "", errPushVault
		}
		return stored, nil
	}
	i := strings.LastIndexByte(stored, ':') + 1
	data, err := base64.RawStdEncoding.DecodeString(stored[i:])
	if err != nil {
		return "", errPushVault
	}
	box, err := pushBox("device")
	if err != nil {
		return "", err
	}
	raw, err := box.Open(nil, nil, data, []byte(stored[:i]+user.String()+"/"+device))
	if err != nil {
		return "", errPushVault
	}
	return string(raw), nil
}

func matchingPushToken(db *gorm.DB, token string) *gorm.DB {
	if !protectPush() {
		return db.Where("fcm_token = ?", token)
	}
	prefix, err := deviceLookup(token)
	if err != nil {
		db.AddError(err)
		return db
	}
	return db.Where("fcm_token LIKE ?", prefix+"%")
}

// Runs after legacy device adoption. Compare the old value so a concurrent
// registration, sign-out or account switch cannot be overwritten.
func protectDeviceTokens(db *gorm.DB) error {
	if !protectPush() {
		return nil
	}
	if _, err := pushKey("device"); err != nil {
		return err
	}
	var rows []models.UserDevice
	err := db.Select("id", "user_id", "device_id", "fcm_token").
		Where("fcm_token <> '' AND fcm_token NOT LIKE ?", devicePrefix+"%").
		FindInBatches(&rows, 100, func(tx *gorm.DB, _ int) error {
			for _, row := range rows {
				sealed, err := sealDeviceToken(row.UserID, row.DeviceID, row.FCMToken)
				if err != nil {
					return err
				}
				if err := tx.Model(&models.UserDevice{}).Where("id = ? AND fcm_token = ?", row.ID, row.FCMToken).
					Update("fcm_token", sealed).Error; err != nil {
					return errPushVault
				}
			}
			return nil
		}).Error
	if err != nil || !db.Migrator().HasColumn("users", "fcm_token") {
		return err
	}
	// The old users column is retained for compatibility. Encrypt its retired
	// values too, binding them to the legacy install used by device adoption.
	var legacy []struct {
		ID       uuid.UUID
		FCMToken string
	}
	return db.Table("users").Select("id", "fcm_token").
		Where("fcm_token <> '' AND fcm_token NOT LIKE ?", devicePrefix+"%").
		FindInBatches(&legacy, 100, func(tx *gorm.DB, _ int) error {
			for _, row := range legacy {
				sealed, err := sealDeviceToken(row.ID, "legacy-"+row.ID.String(), row.FCMToken)
				if err != nil {
					return err
				}
				if err := tx.Table("users").Where("id = ? AND fcm_token = ?", row.ID, row.FCMToken).
					Update("fcm_token", sealed).Error; err != nil {
					return errPushVault
				}
			}
			return nil
		}).Error
}
