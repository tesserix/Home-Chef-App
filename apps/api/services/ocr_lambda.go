package services

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/config"
)

const PrivateOCRMaxBytes = 4 << 20

var errManualReview = errors.New("document needs manual review")

func PrivateOCREnabled() bool {
	return os.Getenv("FE3DR_PRIVATE_OCR") == "enabled"
}

// InspectUpload accepts a processed photo without text. A failed invocation
// cannot authorize persistence, and uncertain text never drives a decision.
func InspectUpload(ctx context.Context, data []byte) (string, error) {
	if !PrivateOCREnabled() {
		return "", nil
	}
	if _, ok := ocrClient.(*privateReader); !ok {
		return "", errors.New("private OCR unavailable")
	}
	text, err := DetectText(ctx, data)
	if errors.Is(err, errManualReview) {
		return "", nil
	}
	return text, err
}

const privateOCRURL = "https://lambda.ap-south-1.amazonaws.com/2015-03-31/functions/fe3dr-production-document-ocr/invocations"

type privateReader struct {
	credentials aws.CredentialsProvider
	http        *http.Client
}

func newPrivateReader() (*privateReader, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion("ap-south-1"))
	if err != nil {
		return nil, fmt.Errorf("load OCR role: %w", err)
	}
	return &privateReader{credentials: cfg.Credentials, http: &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (r *privateReader) Text(ctx context.Context, data []byte, mime string) (string, error) {
	if len(data) == 0 || len(data) > PrivateOCRMaxBytes {
		return "", errors.New("unsupported OCR document size")
	}
	ctx, cancel := context.WithTimeout(ctx, 13*time.Second)
	defer cancel()
	// The Fe3dr worker has no cache or S3 permissions. Use a request-only namespace.
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("create OCR request ID: %w", err)
	}
	body, err := json.Marshal(map[string]any{
		"data": data, "mime": mime, "source": "auto", "owner": hex.EncodeToString(nonce[:]),
	})
	if err != nil {
		return "", fmt.Errorf("encode OCR request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, privateOCRURL, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create OCR request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	credentials, err := r.credentials.Retrieve(ctx)
	if err != nil {
		return "", fmt.Errorf("obtain OCR identity: %w", err)
	}
	digest := sha256.Sum256(body)
	if err := v4.NewSigner().SignHTTP(ctx, credentials, req, hex.EncodeToString(digest[:]), "lambda", "ap-south-1", time.Now()); err != nil {
		return "", fmt.Errorf("sign OCR request: %w", err)
	}
	res, err := r.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("invoke OCR: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("X-Amz-Function-Error") != "" {
		return "", errors.New("OCR worker unavailable")
	}
	payload, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return "", fmt.Errorf("read OCR response: %w", err)
	}
	return privateText(payload)
}

func privateText(payload []byte) (string, error) {
	var result struct {
		Status   string
		Document struct {
			Pages []struct {
				Observations []struct{ Level, Text string }
			}
		}
	}
	if err := json.Unmarshal(payload, &result); err != nil {
		return "", errors.New("invalid OCR response")
	}
	switch result.Status {
	case "unreadable", "review_required":
		return "", errManualReview
	case "completed":
	default:
		return "", errors.New("OCR worker unavailable")
	}
	var lines []string
	for _, page := range result.Document.Pages {
		for _, item := range page.Observations {
			if item.Level == "line" && strings.TrimSpace(item.Text) != "" {
				lines = append(lines, item.Text)
			}
		}
	}
	if len(lines) == 0 {
		return "", errors.New("no readable document lines")
	}
	return strings.Join(lines, "\n"), nil
}
