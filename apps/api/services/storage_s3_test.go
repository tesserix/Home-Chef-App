package services

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/homechef/api/config"
)

func useTestS3(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := s3.NewFromConfig(aws.Config{Region: "ap-south-1", Credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{AccessKeyID: "test", SecretAccessKey: "test"}, nil
	})}, func(options *s3.Options) { options.BaseEndpoint = aws.String(server.URL); options.UsePathStyle = true })
	previous, previousConfig := s3Storage, config.AppConfig
	s3Storage = &s3ObjectStorage{client: client, presigner: s3.NewPresignClient(client)}
	config.AppConfig = &config.Config{GCSPublicBucket: "homechef-assets", GCSPrivateBucket: "homechef-documents", S3PublicBaseURL: "https://api.example.com/assets"}
	t.Cleanup(func() { s3Storage = previous; config.AppConfig = previousConfig })
}

func TestS3UploadStaysPrivateEncryptedAndUsesStableApplicationURL(t *testing.T) {
	var called bool
	useTestS3(t, func(w http.ResponseWriter, r *http.Request) {
		called = true
		if r.Method != "PUT" || !strings.HasPrefix(r.URL.Path, "/homechef-assets/chefs/") {
			t.Errorf("unexpected object request: %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Amz-Server-Side-Encryption") != "AES256" || r.Header.Get("X-Amz-Acl") != "" {
			t.Error("object must be encrypted without a public ACL")
		}
		w.Header().Set("ETag", `"test"`)
		w.WriteHeader(http.StatusOK)
	})
	result, err := UploadPublicFile(context.Background(), "chefs", "image.png", strings.NewReader("image bytes"), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if !called || !strings.HasPrefix(result, "https://api.example.com/assets/chefs/") || strings.Contains(result, "X-Amz-Signature") {
		t.Fatalf("public asset must use a stable authenticated application URL: %s", result)
	}
}

func TestS3RejectsForeignBucketsAndUnsafeKeysBeforeNetworkAccess(t *testing.T) {
	useTestS3(t, func(http.ResponseWriter, *http.Request) { t.Error("invalid request reached S3") })
	for _, input := range [][2]string{{"another-product", "file.png"}, {"homechef-assets", "../documents/secret"}, {"homechef-assets", "/absolute"}, {"homechef-assets", "folder/../../secret"}, {"homechef-assets", "folder\\secret"}} {
		if _, err := UploadFile(context.Background(), input[0], input[1], strings.NewReader("x"), "image/png"); err == nil {
			t.Errorf("accepted unsafe object target: %v", input)
		}
	}
	if _, err := generateSignedURL(context.Background(), "document.pdf", 8*24*time.Hour); err == nil {
		t.Error("accepted overlong private URL lifetime")
	}
}

func TestS3PrivateDeletionAndReadsUseSeparateBuckets(t *testing.T) {
	var deleted bool
	useTestS3(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "DELETE" && r.URL.Path == "/homechef-documents/receipt.pdf" {
			deleted = true
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/homechef-assets/chefs/c/avatar/image.png" {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("image bytes"))
			return
		}
		t.Errorf("unexpected S3 request: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	})
	if err := DeletePrivateFile(context.Background(), "receipt.pdf"); err != nil {
		t.Fatal(err)
	}
	body, contentType, err := ReadPublicAsset(context.Background(), "chefs/c/avatar/image.png")
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil || string(data) != "image bytes" || contentType != "image/png" || !deleted {
		t.Fatal("public reads or private deletion crossed bucket boundaries")
	}
}

func TestS3UploadsNonSeekableReaders(t *testing.T) {
	var received string
	useTestS3(t, func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		received = string(raw)
		w.Header().Set("ETag", `"test"`)
	})
	reader := struct{ io.Reader }{strings.NewReader("streamed upload")}
	if _, err := UploadFile(t.Context(), "homechef-assets", "stream.txt", reader, "text/plain"); err != nil {
		t.Fatal(err)
	}
	if received != "streamed upload" {
		t.Fatalf("received %q", received)
	}
}

func TestScopedStorage(t *testing.T) {
	useTestS3(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected network access") })
	for _, folder := range []string{"chefs/c/pan_card", "orders/o/ready", "order_issues/o", "expenses/c", "delivery-partners/p/driving_license", "chefs/c/fssai/r"} {
		for _, key := range []string{"foreign/photo.png", folder + "2/photo.png", folder + "/../photo.png", folder + "/other/photo.png", folder + "/%2e%2e%2fphoto.png", folder + "/photo.png?x=1"} {
			if _, err := PrivateDownload(t.Context(), folder, key); err == nil {
				t.Errorf("signed foreign key %s", key)
			}
		}
		link, err := PrivateDownload(t.Context(), folder, folder+"/photo.png")
		if err != nil || !strings.Contains(link, "/homechef-documents/"+folder+"/photo.png?") || !strings.Contains(link, "X-Amz-Expires=900&") {
			t.Errorf("bad download scope for %s: %v", folder, err)
		}
	}
	for _, key := range []string{"orders/o/handover/p.png", "orders/o/ready/p.png", "chefs/c/pan/p.png", "expenses/c/receipt.png", "delivery-partners/p/driving_license/document.pdf"} {
		if _, _, err := ReadPublicAsset(t.Context(), key); err == nil {
			t.Error("private key accessible via public handler")
		}
	}
	if _, err := s3Storage.signedURL(t.Context(), "chefs/c/pan/file.pdf", 16*time.Minute); err == nil {
		t.Error("excessive lifetime")
	}
	if err := DeleteAssetURL(t.Context(), "chefs/c/menu/m", "https://api.example.com/assets/chefs/other/menu/m/x.png"); err == nil {
		t.Error("deleted foreign image")
	}
}

func TestOrderMediaScopeAndLegacyReads(t *testing.T) {
	useTestS3(t, func(http.ResponseWriter, *http.Request) { t.Error("should sign locally") })
	folder := "orders/one/handover"
	base := "https://api.example.com/assets/"
	for _, raw := range []string{base + "orders/two/handover/a.jpg", base + "orders/one/ready/a.jpg", "https://other.example.com/assets/" + folder + "/a.jpg", base + folder + "/a.jpg?other", "orders/two/handover/a.jpg"} {
		if _, err := OrderPhotoDownload(t.Context(), folder, raw); err == nil {
			t.Error("accepted foreign order, kind or origin")
		}
	}
	for raw, bucket := range map[string]string{base + folder + "/a.jpg": "homechef-assets", folder + "/a.jpg": "homechef-documents"} {
		link, err := OrderPhotoDownload(t.Context(), folder, raw)
		if err != nil || !strings.Contains(link, "/"+bucket+"/"+folder+"/a.jpg?") || !strings.Contains(link, "X-Amz-Expires=900&") {
			t.Error("wrong order download scope")
		}
	}
}

func TestOnlyDocumentFoldersCanBeSigned(t *testing.T) {
	useTestS3(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected network") })
	for _, folder := range []string{"account-archives/2026/01", "customers/u/avatar", "chefs/c/avatar", "chefs/c/menu/item", "orders/o/not-proof", "delivery-partners/p/photo", "chefs/other/../id_proof", "expenses/c/other"} {
		if _, err := PrivateDownload(t.Context(), folder, folder+"/file.pdf"); err == nil {
			t.Errorf("unexpected signing scope %s", folder)
		}
	}
}
