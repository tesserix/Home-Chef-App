package services

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/homechef/api/config"
	"github.com/homechef/api/models"
)

const downloadTTL = 15 * time.Minute

var errOutsideFolder = errors.New("object outside authorized folder")

// The folder must be derived from the authorized database record, independently
// of the stored key. Uploads generate a single filename, never a subpath.
func InStorageFolder(folder, key string) bool {
	name, ok := strings.CutPrefix(key, folder+"/")
	return ok && validObjectKey(key) && !strings.ContainsAny(name, "/%?#")
}

func PrivateChefDocument(kind models.DocumentType) bool {
	switch kind {
	case models.DocPanCard, models.DocAadhaarCard, models.DocFSSAILicense, models.DocAddressProof, models.DocIDProof, models.DocBankStatement, models.DocFoodSafetyCert, models.DocCancelledCheque, models.DocKitchenPhoto1, models.DocKitchenPhoto2, models.DocKitchenPhoto3:
		return true
	}
	return false
}

func PrivatePartnerDocument(kind models.PartnerDocType) bool {
	switch kind {
	case models.PartnerDocDrivingLicense, models.PartnerDocVehicleRC, models.PartnerDocInsurance, models.PartnerDocAadhaar, models.PartnerDocPanCard, models.PartnerDocPoliceVerification:
		return true
	}
	return models.IsVehiclePhoto(kind)
}

func documentFolder(folder string) bool {
	if !validObjectKey(folder) || strings.ContainsAny(folder, "%?#") {
		return false
	}
	p := strings.Split(folder, "/")
	switch p[0] {
	case "order_issues", "expenses":
		return len(p) == 2
	case "orders":
		return len(p) == 3 && (p[2] == "handover" || p[2] == "ready")
	case "delivery-partners":
		return len(p) == 3 && PrivatePartnerDocument(models.PartnerDocType(p[2]))
	case "chefs":
		if len(p) == 3 {
			return PrivateChefDocument(models.DocumentType(p[2]))
		}
		return (len(p) == 4 || len(p) == 5 && p[4] == "license") && p[2] == "fssai"
	}
	return false
}

func PrivateDownload(ctx context.Context, folder, key string) (string, error) {
	if !documentFolder(folder) || !InStorageFolder(folder, key) {
		return "", errOutsideFolder
	}
	return generateSignedURL(ctx, key, downloadTTL)
}

func assetKey(folder, raw string) (string, error) {
	cfg := config.AppConfig
	if cfg == nil || cfg.GCSPublicBucket == "" {
		return "", ErrStorageUnavailable
	}
	base := "https://storage.googleapis.com/" + cfg.GCSPublicBucket
	if cfg.S3PublicBaseURL != "" {
		base = strings.TrimRight(cfg.S3PublicBaseURL, "/")
	}
	key, ok := strings.CutPrefix(raw, base+"/")
	if !ok || !InStorageFolder(folder, key) {
		return "", errOutsideFolder
	}
	return key, nil
}

func DeleteAssetURL(ctx context.Context, folder, raw string) error {
	key, err := assetKey(folder, raw)
	if err != nil {
		return err
	}
	return DeleteFile(ctx, config.AppConfig.GCSPublicBucket, key)
}

// Older order photos remain in the asset bucket. Their public route is
// disabled. Sign only the exact configured origin and expected order folder.
func OrderPhotoDownload(ctx context.Context, folder, stored string) (string, error) {
	if !strings.HasPrefix(folder, "orders/") || !documentFolder(folder) {
		return "", errOutsideFolder
	}
	if s3Storage != nil && strings.HasPrefix(stored, "https://") {
		key, err := assetKey(folder, stored)
		if err != nil {
			return "", err
		}
		return s3Storage.presign(ctx, config.AppConfig.GCSPublicBucket, key, downloadTTL)
	}
	return PrivateDownload(ctx, folder, stored)
}

func publicMediaKey(key string) bool {
	if !validObjectKey(key) {
		return false
	}
	p := strings.Split(key, "/")
	switch len(p) {
	case 3:
		return p[0] == "reviews"
	case 4:
		switch p[0] {
		case "customers":
			return p[2] == "avatar"
		case "delivery-partners":
			return p[2] == "photo"
		case "chefs":
			return p[2] == "avatar" || p[2] == "profile_image" || p[2] == "banner" || p[2] == "kitchen"
		}
	case 5:
		return p[0] == "chefs" && p[2] == "menu"
	}
	return false
}
