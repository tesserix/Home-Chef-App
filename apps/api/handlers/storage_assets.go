package handlers

import (
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/homechef/api/services"
)

// PublicStorageAsset serves only the configured S3 asset bucket. In AWS this
// origin is private behind the authenticated ALB; document objects use a
// separate bucket and never pass through this handler.
func PublicStorageAsset(c *gin.Context) {
	body, contentType, err := services.ReadPublicAsset(c.Request.Context(), strings.TrimPrefix(c.Param("path"), "/"))
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	defer body.Close()
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Header("Cache-Control", "private, max-age=300")
	switch contentType {
	case "image/jpeg", "image/png", "image/webp", "video/mp4", "video/quicktime", "video/webm":
	default:
		c.Header("Content-Disposition", "attachment")
	}
	c.Header("Content-Type", contentType)
	c.Status(http.StatusOK)
	_, _ = io.Copy(c.Writer, body)
}
