// Package docintel reads document text through the shared Document Intelligence
// OCR service, signed as the HomeChef product.
package docintel

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const maxResponseBytes = 4 << 20

// The service decodes keys from hex and refuses anything shorter than 32 bytes.
const minSecretBytes = 32

var tenantRe = regexp.MustCompile(`^ten_[A-Za-z0-9_]{1,64}$`)

var (
	ErrUnreadable = errors.New("document could not be read")
	ErrDeadline   = errors.New("document reading deadline exceeded")
)

type Config struct {
	UploadURL string
	JobURL    string
	KeyID     string
	Tenant    string
	Secret    []byte
	Deadline  time.Duration
}

type Client struct {
	cfg  Config
	http *http.Client
}

func New(cfg Config) (*Client, error) {
	switch {
	case cfg.UploadURL == "" || cfg.JobURL == "" || cfg.KeyID == "":
		return nil, errors.New("ocr upload url, job url and key id are required")
	case len(cfg.Secret) < minSecretBytes:
		return nil, fmt.Errorf("ocr key must be at least %d bytes", minSecretBytes)
	case !tenantRe.MatchString(cfg.Tenant):
		return nil, errors.New("ocr tenant must match ten_[A-Za-z0-9_]{1,64}")
	case cfg.Deadline <= 0:
		return nil, errors.New("ocr deadline must be positive")
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Deadline}}, nil
}

type upload struct {
	UploadID        string            `json:"upload_id"`
	UploadURL       string            `json:"upload_url"`
	RequiredHeaders map[string]string `json:"required_headers"`
	Status          string            `json:"status"`
}

type job struct {
	JobID  string `json:"job_id"`
	Status string `json:"status"`
}

type result struct {
	Pages []struct {
		Observations []observation `json:"observations"`
	} `json:"pages"`
}

type observation struct {
	Level        string `json:"level"`
	Text         string `json:"text"`
	ReadingOrder int    `json:"reading_order"`
}

// Text uploads one document, runs extraction and returns its lines in reading order, page by page.
func (c *Client) Text(ctx context.Context, data []byte, contentType string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Deadline)
	defer cancel()
	text, err := c.extract(ctx, data, contentType)
	if err != nil && ctx.Err() != nil {
		return "", ErrDeadline
	}
	return text, err
}

func (c *Client) extract(ctx context.Context, data []byte, contentType string) (string, error) {
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	key := fmt.Sprintf("homechef-%s-%d", digest[:32], time.Now().Unix()/600)

	var up upload
	reserve := map[string]any{"content_type": contentType, "content_length": len(data), "sha256": "sha256:" + digest}
	if err := c.call(ctx, http.MethodPost, c.cfg.UploadURL, "/v1/ocr/uploads", reserve, key+"-u", &up); err != nil {
		return "", err
	}
	uploadPath := "/v1/ocr/uploads/" + up.UploadID
	// The idempotency key replays a recent upload of the same bytes, which is already stored.
	var current upload
	if err := c.call(ctx, http.MethodGet, c.cfg.UploadURL, uploadPath, nil, "", &current); err != nil {
		return "", err
	}
	if current.Status == "reserved" {
		if err := c.store(ctx, up, data); err != nil {
			return "", err
		}
		if err := c.call(ctx, http.MethodPost, c.cfg.UploadURL, uploadPath+"/complete", nil, "", &current); err != nil {
			return "", err
		}
	}
	err := c.wait(ctx, c.cfg.UploadURL, uploadPath, func(status string) (bool, error) {
		switch status {
		case "accepted":
			return true, nil
		case "rejected", "expired":
			return true, ErrUnreadable
		}
		return false, nil
	})
	if err != nil {
		return "", err
	}

	var j job
	request := map[string]any{
		"source":           map[string]string{"upload_id": up.UploadID},
		"document_type":    "general",
		"output":           map[string]bool{"text": true, "markdown": false, "layout": true, "evidence": false},
		"processing_class": "interactive",
	}
	if err := c.call(ctx, http.MethodPost, c.cfg.JobURL, "/v1/ocr/jobs", request, key+"-j", &j); err != nil {
		return "", err
	}
	jobPath := "/v1/ocr/jobs/" + j.JobID
	err = c.wait(ctx, c.cfg.JobURL, jobPath, func(status string) (bool, error) {
		switch status {
		case "completed", "partial", "review_required":
			return true, nil
		case "rejected", "cancelled", "cancelling", "failed":
			return true, ErrUnreadable
		}
		return false, nil
	})
	if err != nil {
		return "", err
	}
	var res result
	if err := c.call(ctx, http.MethodGet, c.cfg.JobURL, jobPath+"/result", nil, "", &res); err != nil {
		return "", err
	}
	return res.text(), nil
}

func (r result) text() string {
	var lines []string
	for _, page := range r.Pages {
		level := "paragraph"
		for _, o := range page.Observations {
			if o.Level == "line" {
				level = "line"
				break
			}
		}
		var picked []observation
		for _, o := range page.Observations {
			if o.Level == level && strings.TrimSpace(o.Text) != "" {
				picked = append(picked, o)
			}
		}
		sort.SliceStable(picked, func(a, b int) bool { return picked[a].ReadingOrder < picked[b].ReadingOrder })
		for _, o := range picked {
			lines = append(lines, strings.TrimSpace(o.Text))
		}
	}
	return strings.Join(lines, "\n")
}

func (c *Client) store(ctx context.Context, up upload, data []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, up.UploadURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	for k, v := range up.RequiredHeaders {
		req.Header.Set(k, v)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, maxResponseBytes))
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("ocr upload put: %s", res.Status)
	}
	return nil
}

func (c *Client) wait(ctx context.Context, base, path string, settled func(string) (bool, error)) error {
	pause := 250 * time.Millisecond
	for {
		var state struct {
			Status string `json:"status"`
		}
		if err := c.call(ctx, http.MethodGet, base, path, nil, "", &state); err != nil {
			return err
		}
		if done, err := settled(state.Status); done {
			return err
		}
		select {
		case <-ctx.Done():
			return ErrDeadline
		case <-time.After(pause):
		}
		pause = min(pause*3/2, time.Second)
	}
}

func (c *Client) call(ctx context.Context, method, base, path string, body any, idempotencyKey string, out any) error {
	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, payload)
	if err != nil {
		return err
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	req.Header.Set("X-OCR-Key-Id", c.cfg.KeyID)
	req.Header.Set("X-OCR-Tenant-Id", c.cfg.Tenant)
	req.Header.Set("X-OCR-Timestamp", ts)
	req.Header.Set("X-OCR-Signature", Sign(c.cfg.Secret, c.cfg.KeyID, c.cfg.Tenant, ts, method, path))
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes+1))
	if err != nil {
		return err
	}
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("ocr %s %s: %s", method, path, res.Status)
	}
	if len(raw) > maxResponseBytes {
		return fmt.Errorf("ocr %s %s: response too large", method, path)
	}
	return json.Unmarshal(raw, out)
}

// Sign returns the hex HMAC-SHA256 the service verifies over key id, tenant, timestamp, method and path.
func Sign(secret []byte, keyID, tenant, ts, method, path string) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(keyID + "\n" + tenant + "\n" + ts + "\n" + method + "\n" + path))
	return hex.EncodeToString(mac.Sum(nil))
}
