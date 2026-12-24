package services

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
)

func TestPrivateOCRResponse(t *testing.T) {
	for _, body := range []string{
		"{}",
		`{"status":"review_required","document":{"pages":[{"observations":[{"text":"unverified","level":"line"}]}]}}`,
		`{"status":"completed","document":{"pages":[]}}`,
	} {
		if _, err := privateText([]byte(body)); err == nil {
			t.Fatal("accepted uncertain or empty OCR")
		}
	}
	text, err := privateText([]byte(`{"status":"completed","document":{"pages":[{"observations":[{"level":"line","text":"Food licence"},{"level":"line","text":"Expires 2028"}]}]}}`))
	if err != nil || text != "Food licence\nExpires 2028" {
		t.Fatal("missing document lines")
	}
}

type ocrTransport func(*http.Request) (*http.Response, error)

func (f ocrTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPrivateOCRSignsOnlyDedicatedWorker(t *testing.T) {
	reader := privateReader{
		credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: "fixture", SecretAccessKey: "fixture"}, nil
		}),
		http: &http.Client{Transport: ocrTransport(func(r *http.Request) (*http.Response, error) {
			if !strings.HasSuffix(r.URL.Path, "/fe3dr-production-document-ocr/invocations") || r.Header.Get("Authorization") == "" {
				t.Fatal("wrong worker or missing request signature")
			}
			var input map[string]string
			if json.NewDecoder(r.Body).Decode(&input) != nil || len(input["owner"]) != 64 || input["source"] != "auto" {
				t.Fatal("invalid OCR request")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"X-Amz-Function-Error": {"Unhandled"}}, Body: io.NopCloser(strings.NewReader("{}"))}, nil
		})},
	}
	if _, err := reader.Text(t.Context(), []byte("example"), "image/png"); err == nil || !strings.Contains(err.Error(), "worker unavailable") {
		t.Fatal("worker failure must not produce document fields")
	}
}
