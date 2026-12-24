package services

import (
	"testing"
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
