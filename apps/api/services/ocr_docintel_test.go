package services

import (
	"strings"
	"testing"
)

func setOCREnv(t *testing.T, secret string) {
	t.Setenv("OCR_UPLOAD_URL", "http://upload")
	t.Setenv("OCR_JOB_URL", "http://job")
	t.Setenv("OCR_KEY_ID", "homechef-v1")
	t.Setenv("OCR_TENANT", "ten_homechef")
	t.Setenv("OCR_KEY_SECRET", secret)
}

func TestInitOCRUsesTheDocumentIntelligenceCredential(t *testing.T) {
	t.Cleanup(func() { ocrClient = nil })
	setOCREnv(t, " "+strings.Repeat("ab", 32)+"\n")
	if err := InitOCR(); err != nil || ocrClient == nil {
		t.Fatalf("InitOCR = %v", err)
	}
}

func TestInitOCRRefusesAnUnusableCredential(t *testing.T) {
	cases := map[string]string{
		"missing":   "",
		"not hex":   strings.Repeat("zz", 32),
		"too short": strings.Repeat("ab", 31),
	}
	for name, secret := range cases {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(func() { ocrClient = nil })
			setOCREnv(t, secret)
			if err := InitOCR(); err == nil || ocrClient != nil {
				t.Errorf("InitOCR = %v, want an error and no client", err)
			}
		})
	}
}

func TestDetectTextFailsWithoutOCR(t *testing.T) {
	ocrClient = nil
	if _, err := DetectText(t.Context(), []byte("\xff\xd8\xff\xe0")); err == nil {
		t.Error("want an error when OCR is not configured")
	}
}

func TestOCRContentTypeAcceptsOnlyDocumentFormats(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{"jpeg", "\xff\xd8\xff\xe0\x00\x10JFIF", "image/jpeg"},
		{"png", "\x89PNG\r\n\x1a\n", "image/png"},
		{"webp", "RIFF\x00\x00\x00\x00WEBPVP8 ", "image/webp"},
		{"pdf", "%PDF-1.7\n", "application/pdf"},
		{"gif", "GIF89a", ""},
		{"text", "hello", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := ocrContentType([]byte(c.data))
			if got != c.want || (c.want == "") != (err != nil) {
				t.Errorf("ocrContentType = %q, %v; want %q", got, err, c.want)
			}
		})
	}
}
