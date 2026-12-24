package services

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/homechef/api/services/docintel"
	"github.com/homechef/api/services/docverify"
)

// OCRDeadline bounds one document read; handlers calling OCR keep their response open this long.
const OCRDeadline = 20 * time.Second

// ocrClient reads documents through the shared Document Intelligence service.
// Initialised at startup via InitOCR.
var ocrClient interface {
	Text(context.Context, []byte, string) (string, error)
}

// InitOCR configures the Document Intelligence client. Callers should treat a
// failure as non-fatal — OCR is a convenience (pre-fill), never a hard dependency.
func InitOCR() error {
	if os.Getenv("FE3DR_PRIVATE_OCR") == "enabled" {
		reader, err := newPrivateReader()
		if err != nil {
			return err
		}
		ocrClient = reader
		return nil
	}
	secret, err := hex.DecodeString(strings.TrimSpace(os.Getenv("OCR_KEY_SECRET")))
	if err != nil {
		return fmt.Errorf("OCR_KEY_SECRET must be hex: %w", err)
	}
	c, err := docintel.New(docintel.Config{
		UploadURL: os.Getenv("OCR_UPLOAD_URL"),
		JobURL:    os.Getenv("OCR_JOB_URL"),
		KeyID:     os.Getenv("OCR_KEY_ID"),
		Tenant:    os.Getenv("OCR_TENANT"),
		Secret:    secret,
		Deadline:  OCRDeadline,
	})
	if err != nil {
		return err
	}
	ocrClient = c
	return nil
}

func ocrContentType(data []byte) (string, error) {
	ct := http.DetectContentType(data)
	if IsImageContentType(ct) || ct == "application/pdf" {
		return ct, nil
	}
	return "", fmt.Errorf("unsupported OCR content type %q", ct)
}

// OCRResult holds the fields we try to lift off a document image. Both are
// best-effort — the chef always confirms/edits before anything is saved.
type OCRResult struct {
	FSSAINumber string `json:"fssaiNumber"`
	ExpiryDate  string `json:"expiryDate"` // ISO YYYY-MM-DD
	// PanNumber — detected PAN (ABCDE1234F) on an ID upload, for pre-fill.
	PanNumber string `json:"panNumber,omitempty"`
	// BillDate — the likely issue date of a utility bill (address proof),
	// ISO YYYY-MM-DD. Drives the 3-month recency guardrail.
	BillDate string `json:"billDate,omitempty"`
}

var (
	// FSSAI licence numbers are exactly 14 digits.
	fssaiRe = regexp.MustCompile(`\b(\d{14})\b`)
	// Numeric dates: 01/01/2027, 1-1-27, 01.01.2027 (Indian DD/MM/YYYY).
	numDateRe = regexp.MustCompile(`(\d{1,2})\s*[/\-.]\s*(\d{1,2})\s*[/\-.]\s*(\d{2,4})`)
	// Month-name dates: 01 Jan 2027 / 1 January 2027.
	monDateRe = regexp.MustCompile(`(?i)(\d{1,2})\s+([A-Za-z]{3,9})\.?\s+(\d{4})`)
	// PAN: five letters, four digits, one letter.
	panOcrRe = regexp.MustCompile(`\b([A-Z]{5}\d{4}[A-Z])\b`)
)

var monthAbbrev = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
	"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
}

// DetectText runs document-text OCR on an image and returns the raw text.
func DetectText(ctx context.Context, imageBytes []byte) (string, error) {
	if ocrClient == nil {
		return "", fmt.Errorf("document intelligence OCR not configured")
	}
	ct, err := ocrContentType(imageBytes)
	if err != nil {
		return "", err
	}
	text, err := ocrClient.Text(ctx, imageBytes, ct)
	if err != nil {
		return "", fmt.Errorf("document intelligence OCR failed: %w", err)
	}
	return text, nil
}

// DetectDocumentFields runs document-text OCR on an image and extracts the
// FSSAI number + expiry date. Returns a zero-value result (no error) when the
// fields aren't found, so the caller can degrade to manual entry.
func DetectDocumentFields(ctx context.Context, imageBytes []byte) (OCRResult, error) {
	var res OCRResult
	text, err := DetectText(ctx, imageBytes)
	if err != nil {
		return res, err
	}
	if m := fssaiRe.FindString(text); m != "" {
		res.FSSAINumber = m
	}
	res.ExpiryDate = extractExpiry(text)
	if m := panOcrRe.FindString(strings.ToUpper(text)); m != "" {
		res.PanNumber = m
	}
	if billDate, ok := ExtractBillDate(text); ok {
		res.BillDate = billDate.Format("2006-01-02")
	}
	return res, nil
}

// ExtractBillDate finds the likely issue date of a utility bill: the latest
// date on the page that isn't far in the future (a bill carries its bill date
// plus a due date up to ~6 weeks ahead; anything later is a validity/expiry
// on some other document). Used by the address-proof recency guardrail.
func ExtractBillDate(text string) (time.Time, bool) {
	horizon := time.Now().AddDate(0, 0, 45)
	var best time.Time
	for _, dm := range collectDates(text) {
		if dm.t.After(horizon) || dm.t.Year() < 2000 {
			continue
		}
		if dm.t.After(best) {
			best = dm.t
		}
	}
	return best, !best.IsZero()
}

// AddressProofTooOld reports whether a bill dated billDate falls outside the
// allowed window: the current calendar month or the three before it.
func AddressProofTooOld(billDate, now time.Time) bool {
	windowStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -3, 0)
	return billDate.Before(windowStart)
}

// AssessDocumentImage OCRs an image and returns a genuineness verdict for the
// claimed document type. Errors when OCR is unavailable so the caller can
// decide to fail open.
func AssessDocumentImage(ctx context.Context, imageBytes []byte, claimedType string) (docverify.Verdict, error) {
	text, err := DetectText(ctx, imageBytes)
	if err != nil {
		return docverify.Verdict{}, err
	}
	return docverify.Assess(claimedType, text), nil
}

type dateMatch struct {
	iso string
	idx int
	t   time.Time
}

// collectDates finds every parseable date on the page (numeric and
// month-name forms) with its text offset. Shared by the expiry and
// bill-date extractors.
func collectDates(text string) []dateMatch {
	var matches []dateMatch
	for _, m := range numDateRe.FindAllStringSubmatchIndex(text, -1) {
		if iso, t, ok := buildISO(text[m[2]:m[3]], text[m[4]:m[5]], text[m[6]:m[7]]); ok {
			matches = append(matches, dateMatch{iso, m[0], t})
		}
	}
	for _, m := range monDateRe.FindAllStringSubmatchIndex(text, -1) {
		mon := strings.ToLower(text[m[4]:m[5]])
		moNum, ok := monthAbbrev[mon[:min(3, len(mon))]]
		if !ok {
			continue
		}
		if iso, t, ok2 := buildISO(text[m[2]:m[3]], strconv.Itoa(moNum), text[m[6]:m[7]]); ok2 {
			matches = append(matches, dateMatch{iso, m[0], t})
		}
	}
	return matches
}

// extractExpiry finds the most likely expiry date in the OCR text: it prefers
// a date sitting just after a "valid upto / validity / expiry" keyword and in
// the future, falling back to the latest plausible date on the page.
func extractExpiry(text string) string {
	lower := strings.ToLower(text)
	matches := collectDates(text)
	if len(matches) == 0 {
		return ""
	}

	keywords := []string{"valid upto", "valid up to", "validity", "valid till", "expiry", "expires", "upto"}
	best, bestScore := "", -1
	for _, dm := range matches {
		score := 0
		if dm.t.After(time.Now()) {
			score += 2
		}
		start := dm.idx - 40
		if start < 0 {
			start = 0
		}
		before := lower[start:dm.idx]
		for _, k := range keywords {
			if strings.Contains(before, k) {
				score += 5
				break
			}
		}
		if score > bestScore {
			bestScore, best = score, dm.iso
		}
	}
	if bestScore <= 0 {
		// No keyword/future signal — take the latest date on the page.
		latest := matches[0]
		for _, dm := range matches[1:] {
			if dm.t.After(latest.t) {
				latest = dm
			}
		}
		best = latest.iso
	}
	return best
}

// buildISO validates a D/M/Y triple and returns it as YYYY-MM-DD. Rejects
// impossible dates (e.g. 31/02) by checking the round-trip.
func buildISO(dStr, moStr, yStr string) (string, time.Time, bool) {
	d, e1 := strconv.Atoi(strings.TrimSpace(dStr))
	mo, e2 := strconv.Atoi(strings.TrimSpace(moStr))
	y, e3 := strconv.Atoi(strings.TrimSpace(yStr))
	if e1 != nil || e2 != nil || e3 != nil {
		return "", time.Time{}, false
	}
	if y < 100 {
		y += 2000
	}
	if mo < 1 || mo > 12 || d < 1 || d > 31 {
		return "", time.Time{}, false
	}
	t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
	if t.Day() != d || int(t.Month()) != mo {
		return "", time.Time{}, false
	}
	return t.Format("2006-01-02"), t, true
}
