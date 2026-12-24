package handlers

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/homechef/api/services"
)

// inspectUpload runs after authorization and file validation, before storage
// or forwarding. Return the text only to the current request's document checks.
func inspectUpload(c *gin.Context, file io.ReadSeeker) (string, bool) {
	if !services.PrivateOCREnabled() {
		return "", true
	}
	data, err := io.ReadAll(io.LimitReader(file, services.PrivateOCRMaxBytes+1))
	_, seekErr := file.Seek(0, io.SeekStart)
	if err != nil || seekErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Could not read file"})
		return "", false
	}
	if len(data) > services.PrivateOCRMaxBytes {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "Choose a file of 4 MiB or smaller."})
		return "", false
	}
	holdForOCR(c)
	text, err := services.InspectUpload(c.Request.Context(), data)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Could not process this upload. Please retry."})
		return "", false
	}
	return text, true
}

// A video declaration alone must not exempt an image or PDF from OCR.
func kitchenVideoMatches(file io.ReadSeeker, declared string) bool {
	var prefix [512]byte
	n, err := io.ReadFull(file, prefix[:])
	_, seekErr := file.Seek(0, io.SeekStart)
	if seekErr != nil || (err != nil && err != io.ErrUnexpectedEOF) {
		return false
	}
	switch strings.ToLower(declared) {
	case "video/quicktime":
		return n >= 12 && string(prefix[4:12]) == "ftypqt  "
	case "video/mp4":
		return http.DetectContentType(prefix[:n]) == "video/mp4"
	case "video/webm":
		return bytes.HasPrefix(prefix[:n], []byte{0x1a, 0x45, 0xdf, 0xa3}) &&
			bytes.Contains(prefix[:n], []byte("webm"))
	}
	return false
}
