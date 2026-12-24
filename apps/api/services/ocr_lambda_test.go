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

func TestPrivateOCRUploadIsolation(t *testing.T) {
	previous := ocrClient
	t.Cleanup(func() { ocrClient = previous })
	t.Setenv("FE3DR_PRIVATE_OCR", "enabled")
	owners := map[string]bool{}
	status := "unreadable"
	ocrClient = &privateReader{
		credentials: aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: "fixture", SecretAccessKey: "fixture"}, nil
		}),
		http: &http.Client{Transport: ocrTransport(func(r *http.Request) (*http.Response, error) {
			var input struct {
				Owner, Mime string
				Data        []byte
			}
			if json.NewDecoder(r.Body).Decode(&input) != nil || input.Mime != "application/pdf" ||
				string(input.Data) != "%PDF-1.7" || len(input.Owner) != 64 || owners[input.Owner] {
				t.Fatal("incorrect document or reused upload identity")
			}
			owners[input.Owner] = true
			body := `{"status":"` + status + `","document":{"pages":[{"observations":[{"level":"line","text":"private"}]}]}}`
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
		})},
	}
	for _, state := range []string{"unreadable", "review_required", "completed", "timeout", "unavailable", "unexpected"} {
		status = state
		text, err := InspectUpload(t.Context(), []byte("%PDF-1.7"))
		wantErr := state == "timeout" || state == "unavailable" || state == "unexpected"
		if (err != nil) != wantErr || (state == "completed" && text != "private") || (state != "completed" && text != "") {
			t.Fatalf("wrong upload decision for %s", state)
		}
	}
	if len(owners) != 6 {
		t.Fatal("missing independent OCR invocations")
	}
	ocrClient = nil
	if _, err := InspectUpload(t.Context(), []byte("%PDF-1.7")); err == nil {
		t.Fatal("private OCR must fail closed when initialization fails")
	}
}
