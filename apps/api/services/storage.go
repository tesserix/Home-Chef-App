package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"cloud.google.com/go/storage"
	"github.com/google/uuid"
	"github.com/homechef/api/config"
)

var storageClient *storage.Client

func InitStorage() error {
	ctx := context.Background()
	if config.AppConfig.StorageProvider == "s3" {
		initCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		return initS3Storage(initCtx)
	}
	if config.AppConfig.StorageProvider != "" && config.AppConfig.StorageProvider != "gcs" {
		return errors.New("unsupported storage provider")
	}
	client, err := storage.NewClient(ctx) // Uses default credentials (WI on GKE)
	if err != nil {
		return fmt.Errorf("failed to create GCS client: %w", err)
	}
	storageClient = client
	return nil
}

func CloseStorage() {
	if storageClient != nil {
		storageClient.Close()
	}
}

// ErrStorageUnavailable is returned when the GCS client was never initialised.
//
// InitStorage is non-fatal in both entrypoints, so storageClient can legitimately
// be nil in a running process. Dereferencing it panicked instead of erroring —
// which took down the whole account-purge batch rather than one upload, because
// that sweeper recovers at the top of its scan. A typed error lets callers log,
// retry, or continue as their situation warrants.
var ErrStorageUnavailable = errors.New("storage: GCS client not initialised")

// UploadFile uploads a file to the specified bucket and returns the object path
func UploadFile(ctx context.Context, bucket, objectPath string, reader io.Reader, contentType string) (string, error) {
	return uploadFile(ctx, bucket, objectPath, reader, contentType, "private, no-store")
}

func uploadFile(ctx context.Context, bucket, objectPath string, reader io.Reader, contentType, cacheControl string) (string, error) {
	if s3Storage != nil {
		if err := s3Storage.upload(ctx, bucket, objectPath, reader, contentType, cacheControl); err != nil {
			return "", err
		}
		return objectPath, nil
	}
	if storageClient == nil {
		return "", ErrStorageUnavailable
	}
	obj := storageClient.Bucket(bucket).Object(objectPath)
	writer := obj.NewWriter(ctx)
	writer.ContentType = contentType
	writer.CacheControl = cacheControl

	if _, err := io.Copy(writer, reader); err != nil {
		return "", fmt.Errorf("failed to write to GCS: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("failed to close GCS writer: %w", err)
	}

	return objectPath, nil
}

// UploadPublicFile uploads to the public assets bucket.
// Returns the public URL: https://storage.googleapis.com/{bucket}/{path}
func UploadPublicFile(ctx context.Context, folder string, fileName string, reader io.Reader, contentType string) (string, error) {
	bucket := config.AppConfig.GCSPublicBucket
	ext := uploadExtension(fileName, contentType)
	objectPath := fmt.Sprintf("%s/%s%s", folder, uuid.New().String(), ext)

	if _, err := uploadFile(ctx, bucket, objectPath, reader, contentType, "public, max-age=31536000, immutable"); err != nil {
		return "", err
	}

	if s3Storage != nil {
		return publicAssetURL(objectPath), nil
	}
	return fmt.Sprintf("https://storage.googleapis.com/%s/%s", bucket, objectPath), nil
}

// UploadPrivateFile uploads to the private docs bucket.
// Returns the object path (not a public URL — use signed URLs for access).
func UploadPrivateFile(ctx context.Context, folder string, fileName string, reader io.Reader, contentType string) (string, error) {
	if !documentFolder(folder) {
		return "", errOutsideFolder
	}
	bucket := config.AppConfig.GCSPrivateBucket
	ext := uploadExtension(fileName, contentType)
	objectPath := fmt.Sprintf("%s/%s%s", folder, uuid.New().String(), ext)

	if _, err := UploadFile(ctx, bucket, objectPath, reader, contentType); err != nil {
		return "", err
	}

	return objectPath, nil
}

func uploadExtension(fileName, contentType string) string {
	switch strings.ToLower(contentType) {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "application/pdf":
		return ".pdf"
	case "video/mp4":
		return ".mp4"
	case "video/quicktime":
		return ".mov"
	case "video/webm":
		return ".webm"
	}
	ext := strings.ToLower(path.Ext(fileName))
	if len(ext) < 2 || len(ext) > 10 {
		return ""
	}
	for _, char := range ext[1:] {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') {
			return ""
		}
	}
	return ext
}

// GenerateSignedURL generates a temporary signed URL for a private file
func generateSignedURL(ctx context.Context, objectPath string, expiry time.Duration) (string, error) {
	if s3Storage != nil {
		return s3Storage.signedURL(ctx, objectPath, expiry)
	}
	if storageClient == nil {
		return "", ErrStorageUnavailable
	}
	bucket := config.AppConfig.GCSPrivateBucket
	url, err := storageClient.Bucket(bucket).SignedURL(objectPath, &storage.SignedURLOptions{
		Method:  "GET",
		Expires: time.Now().Add(expiry),
	})
	if err != nil {
		return "", fmt.Errorf("failed to generate signed URL: %w", err)
	}
	return url, nil
}

// DeleteFile removes a file from a bucket
func DeleteFile(ctx context.Context, bucket, objectPath string) error {
	if s3Storage != nil {
		return s3Storage.delete(ctx, bucket, objectPath)
	}
	if storageClient == nil {
		return ErrStorageUnavailable
	}
	return storageClient.Bucket(bucket).Object(objectPath).Delete(ctx)
}

// DeletePrivateFile removes an object from the private bucket by the path
// UploadPrivateFile returned. Callers that drop the DB row pointing at a
// document must call this too, or the file outlives every record of it.
func DeletePrivateFile(ctx context.Context, objectPath string) error {
	if objectPath == "" {
		return nil
	}
	return DeleteFile(ctx, config.AppConfig.GCSPrivateBucket, objectPath)
}

// IsImageContentType checks if a content type is an allowed image type
func IsImageContentType(ct string) bool {
	ct = strings.ToLower(ct)
	return ct == "image/jpeg" || ct == "image/png" || ct == "image/webp"
}

// IsDocContentType checks if a content type is an allowed document type
func IsDocContentType(ct string) bool {
	ct = strings.ToLower(ct)
	return ct == "image/jpeg" || ct == "image/png" || ct == "application/pdf"
}

// IsVideoContentType checks if a content type is an allowed video type. Used by
// the kitchen-media upload so chefs can attach a short kitchen walkthrough clip
// alongside their photos.
func IsVideoContentType(ct string) bool {
	ct = strings.ToLower(ct)
	return ct == "video/mp4" || ct == "video/quicktime" || ct == "video/webm"
}
