package handlers

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func TestOCRUploadRejectsOversizeBeforeReadingWorker(t *testing.T) {
	t.Setenv("FE3DR_PRIVATE_OCR", "enabled")
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	file := bytes.NewReader(make([]byte, (4<<20)+1))
	if _, ok := inspectUpload(c, file); ok || w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize upload returned %d", w.Code)
	}
}

func TestOCRCannotBeBypassedByVideoHeader(t *testing.T) {
	for _, tc := range []struct {
		mime, data string
		video      bool
	}{
		{"video/mp4", "%PDF-1.7 document", false},
		{"video/quicktime", "\xff\xd8\xff photo", false},
		{"video/webm", "\x89PNG\r\n\x1a\n", false},
		{"video/mp4", "\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42", true},
		{"video/quicktime", "\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00qt  ", true},
		{"video/webm", "\x1a\x45\xdf\xa3\x87\x42\x82\x84webm", true},
	} {
		file := bytes.NewReader([]byte(tc.data))
		if kitchenVideoMatches(file, tc.mime) != tc.video || file.Len() != len(tc.data) {
			t.Errorf("wrong video decision or stream position for %s", tc.mime)
		}
	}
}

func TestOCRUnavailableStopsAvatarBeforeStorage(t *testing.T) {
	t.Setenv("FE3DR_PRIVATE_OCR", "enabled")
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file"; filename="avatar.jpg"`},
		"Content-Type":        {"image/jpeg"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte("\xff\xd8\xff\xe0")); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("userID", uuid.New())
	c.Request = httptest.NewRequest(http.MethodPost, "/customer/avatar", &body)
	c.Request.Header.Set("Content-Type", form.FormDataContentType())
	(&CustomerHandler{}).UploadAvatar(c)
	if w.Code != http.StatusServiceUnavailable || !bytes.Contains(w.Body.Bytes(), []byte("retry")) {
		t.Fatalf("expected a retryable failure, got %d", w.Code)
	}
}
