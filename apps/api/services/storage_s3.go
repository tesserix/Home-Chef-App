package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/homechef/api/config"
)

type s3ObjectStorage struct {
	client    *s3.Client
	presigner *s3.PresignClient
}

var s3Storage *s3ObjectStorage

func initS3Storage(ctx context.Context) error {
	cfg := config.AppConfig
	if cfg.GCSPublicBucket == "" || cfg.GCSPrivateBucket == "" || cfg.GCSPublicBucket == cfg.GCSPrivateBucket {
		return errors.New("S3 requires separate configured asset and document buckets")
	}
	base, err := url.Parse(cfg.S3PublicBaseURL)
	if err != nil || base.Scheme != "https" || base.Hostname() == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return errors.New("S3 public asset base must be an HTTPS URL without credentials or query parameters")
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		return errors.New("could not load AWS workload identity configuration")
	}
	if _, err := awsCfg.Credentials.Retrieve(ctx); err != nil {
		return errors.New("AWS workload identity is unavailable")
	}
	client := s3.NewFromConfig(awsCfg)
	s3Storage = &s3ObjectStorage{client: client, presigner: s3.NewPresignClient(client)}
	return nil
}

func validObjectKey(key string) bool {
	if key == "" || len(key) > 1024 || strings.HasPrefix(key, "/") || strings.ContainsAny(key, "\\\x00\r\n") {
		return false
	}
	for _, part := range strings.Split(key, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}
func s3TargetAllowed(bucket, key string) bool {
	cfg := config.AppConfig
	return cfg != nil && (bucket == cfg.GCSPublicBucket || bucket == cfg.GCSPrivateBucket) && validObjectKey(key)
}
func (store *s3ObjectStorage) upload(ctx context.Context, bucket, key string, reader io.Reader, contentType, cacheControl string) error {
	if !s3TargetAllowed(bucket, key) {
		return errors.New("invalid storage target")
	}
	_, err := transfermanager.New(store.client, func(options *transfermanager.Options) {
		options.Concurrency = 1
		options.PartSizeBytes = 5 * 1024 * 1024
		options.FailTimeout = 5 * time.Second
	}).UploadObject(ctx, &transfermanager.UploadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), Body: reader, ContentType: aws.String(contentType), CacheControl: aws.String(cacheControl), ServerSideEncryption: types.ServerSideEncryptionAes256})
	if err != nil {
		return errors.New("S3 object upload failed")
	}
	return nil
}
func (store *s3ObjectStorage) signedURL(ctx context.Context, key string, expiry time.Duration) (string, error) {
	return store.presign(ctx, config.AppConfig.GCSPrivateBucket, key, expiry)
}
func (store *s3ObjectStorage) presign(ctx context.Context, bucket, key string, expiry time.Duration) (string, error) {
	if !s3TargetAllowed(bucket, key) || expiry <= 0 || expiry > downloadTTL {
		return "", errors.New("invalid private storage target or URL lifetime")
	}
	result, err := store.presigner.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)}, func(options *s3.PresignOptions) { options.Expires = expiry })
	if err != nil {
		return "", errors.New("S3 signed download URL could not be generated")
	}
	return result.URL, nil
}
func (store *s3ObjectStorage) delete(ctx context.Context, bucket, key string) error {
	if !s3TargetAllowed(bucket, key) {
		return errors.New("invalid storage target")
	}
	_, err := store.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		return errors.New("S3 object deletion failed")
	}
	return nil
}
func publicAssetURL(key string) string {
	segments := strings.Split(key, "/")
	for i, segment := range segments {
		segments[i] = url.PathEscape(segment)
	}
	return strings.TrimRight(config.AppConfig.S3PublicBaseURL, "/") + "/" + strings.Join(segments, "/")
}

// ReadPublicAsset exposes only the asset bucket through the authenticated
// application origin. Private document objects are never served by this path.
func ReadPublicAsset(ctx context.Context, key string) (io.ReadCloser, string, error) {
	if s3Storage == nil {
		return nil, "", ErrStorageUnavailable
	}
	if !publicMediaKey(key) {
		return nil, "", errors.New("invalid asset path")
	}
	result, err := s3Storage.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(config.AppConfig.GCSPublicBucket), Key: aws.String(key)})
	if err != nil {
		return nil, "", errors.New("asset unavailable")
	}
	if result.Body == nil {
		return nil, "", fmt.Errorf("asset body unavailable")
	}
	return result.Body, aws.ToString(result.ContentType), nil
}
