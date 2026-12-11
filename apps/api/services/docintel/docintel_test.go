package docintel

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

var secret = []byte("0123456789abcdef0123456789abcdef")

type fakeDI struct {
	t           *testing.T
	mu          sync.Mutex
	uploadState string
	jobState    string
	result      string
	failPath    string
	stored      []byte
	storedType  string
	signed      int
	keys        []string
}

func newFake(t *testing.T) (*fakeDI, *httptest.Server) {
	f := &fakeDI{t: t, uploadState: "reserved", jobState: "completed", result: `{"pages":[
		{"observations":[
			{"level":"line","text":"Valid Upto 15/06/2027","reading_order":1},
			{"level":"paragraph","text":"ignored paragraph","reading_order":0},
			{"level":"line","text":"FSSAI Licence 12345678901234","reading_order":0}]},
		{"observations":[{"level":"line","text":"  Page two  ","reading_order":0}]}]}`}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeDI) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/put/upl_1" {
		f.stored, _ = io.ReadAll(r.Body)
		f.storedType = r.Header.Get("Content-Type")
		if r.Header.Get("X-OCR-Signature") != "" {
			f.t.Error("signed headers leaked to the storage URL")
		}
		return
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(strings.Join([]string{"homechef-v1", "ten_homechef", r.Header.Get("X-OCR-Timestamp"), r.Method, r.URL.RequestURI()}, "\n")))
	if r.Header.Get("X-OCR-Key-Id") != "homechef-v1" || r.Header.Get("X-OCR-Tenant-Id") != "ten_homechef" ||
		!hmac.Equal([]byte(r.Header.Get("X-OCR-Signature")), []byte(hex.EncodeToString(mac.Sum(nil)))) {
		http.Error(w, `{"code":"unauthorized"}`, http.StatusUnauthorized)
		return
	}
	f.signed++
	if r.URL.Path == f.failPath {
		http.Error(w, `{"code":"unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	if key := r.Header.Get("Idempotency-Key"); key != "" {
		f.keys = append(f.keys, key)
	}
	switch r.Method + " " + r.URL.Path {
	case "POST /v1/ocr/uploads":
		var body struct {
			ContentType   string `json:"content_type"`
			ContentLength int    `json:"content_length"`
			SHA256        string `json:"sha256"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		sum := sha256.Sum256([]byte("photo"))
		if body.ContentType != "image/jpeg" || body.ContentLength != 5 || body.SHA256 != "sha256:"+hex.EncodeToString(sum[:]) {
			f.t.Errorf("upload reservation = %+v", body)
		}
		writeJSON(w, map[string]any{"upload_id": "upl_1", "upload_url": "http://" + r.Host + "/put/upl_1", "required_headers": map[string]string{"Content-Type": "image/jpeg"}, "status": "reserved"})
	case "GET /v1/ocr/uploads/upl_1":
		writeJSON(w, map[string]any{"upload_id": "upl_1", "status": f.uploadState})
	case "POST /v1/ocr/uploads/upl_1/complete":
		if f.uploadState == "reserved" {
			f.uploadState = "accepted"
		}
		writeJSON(w, map[string]any{"upload_id": "upl_1", "status": "scanning"})
	case "POST /v1/ocr/jobs":
		var body struct {
			Source struct {
				UploadID string `json:"upload_id"`
			} `json:"source"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Source.UploadID != "upl_1" {
			f.t.Errorf("job source = %q", body.Source.UploadID)
		}
		writeJSON(w, map[string]any{"job_id": "job_1", "status": "queued"})
	case "GET /v1/ocr/jobs/job_1":
		writeJSON(w, map[string]any{"job_id": "job_1", "status": f.jobState})
	case "GET /v1/ocr/jobs/job_1/result":
		_, _ = io.WriteString(w, f.result)
	default:
		http.NotFound(w, r)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func client(t *testing.T, srv *httptest.Server, deadline time.Duration) *Client {
	t.Helper()
	c, err := New(Config{UploadURL: srv.URL, JobURL: srv.URL, KeyID: "homechef-v1", Tenant: "ten_homechef", Secret: secret, Deadline: deadline})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTextReadsADocumentThroughTheSignedProductAPI(t *testing.T) {
	f, srv := newFake(t)
	text, err := client(t, srv, 5*time.Second).Text(t.Context(), []byte("photo"), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if want := "FSSAI Licence 12345678901234\nValid Upto 15/06/2027\nPage two"; text != want {
		t.Errorf("text = %q, want %q", text, want)
	}
	if string(f.stored) != "photo" || f.storedType != "image/jpeg" {
		t.Errorf("stored %q as %q", f.stored, f.storedType)
	}
	if len(f.keys) != 2 || f.keys[0] == f.keys[1] {
		t.Errorf("idempotency keys = %v, want one per upload and job", f.keys)
	}
}

func TestTextFallsBackToParagraphsWhenNoLinesAreReturned(t *testing.T) {
	f, srv := newFake(t)
	f.result = `{"pages":[{"observations":[{"level":"paragraph","text":"Electricity bill 01/09/2026","reading_order":0}]}]}`
	text, err := client(t, srv, 5*time.Second).Text(t.Context(), []byte("photo"), "image/jpeg")
	if err != nil || text != "Electricity bill 01/09/2026" {
		t.Errorf("text = %q, %v", text, err)
	}
}

func TestTextFailsWhenTheDocumentCannotBeRead(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*fakeDI)
	}{
		{"rejected upload", func(f *fakeDI) { f.uploadState = "rejected" }},
		{"rejected job", func(f *fakeDI) { f.jobState = "rejected" }},
		{"service unavailable", func(f *fakeDI) { f.failPath = "/v1/ocr/jobs" }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, srv := newFake(t)
			c.mutate(f)
			if text, err := client(t, srv, 5*time.Second).Text(t.Context(), []byte("photo"), "image/jpeg"); err == nil {
				t.Errorf("text = %q, want an error", text)
			}
		})
	}
}

func TestTextStopsAtTheDeadline(t *testing.T) {
	f, srv := newFake(t)
	f.jobState = "running"
	start := time.Now()
	if _, err := client(t, srv, 400*time.Millisecond).Text(t.Context(), []byte("photo"), "image/jpeg"); err == nil {
		t.Fatal("want a deadline error")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("took %s past a 400ms deadline", elapsed)
	}
}

func TestNewRejectsCredentialsTheServiceWouldRefuse(t *testing.T) {
	valid := Config{UploadURL: "http://u", JobURL: "http://j", KeyID: "homechef-v1", Tenant: "ten_homechef", Secret: secret, Deadline: time.Second}
	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{"short secret", func(c *Config) { c.Secret = secret[:31] }},
		{"tenant without prefix", func(c *Config) { c.Tenant = "homechef" }},
		{"tenant with dash", func(c *Config) { c.Tenant = "ten_home-chef" }},
		{"missing key id", func(c *Config) { c.KeyID = "" }},
		{"missing job url", func(c *Config) { c.JobURL = "" }},
		{"no deadline", func(c *Config) { c.Deadline = 0 }},
	}
	if _, err := New(valid); err != nil {
		t.Fatalf("valid config: %v", err)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := valid
			c.mutate(&cfg)
			if _, err := New(cfg); err == nil {
				t.Error("want an error")
			}
		})
	}
}
