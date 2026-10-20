package handlers

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestHoldForOCRKeepsTheResponseOpenPastTheServerWriteTimeout(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/ocr", func(c *gin.Context) {
		holdForOCR(c)
		time.Sleep(300 * time.Millisecond)
		c.String(http.StatusOK, "read")
	})
	srv := httptest.NewUnstartedServer(r)
	srv.Config.WriteTimeout = 100 * time.Millisecond
	srv.Start()
	defer srv.Close()

	res, err := http.Get(srv.URL + "/ocr")
	if err != nil {
		t.Fatalf("response cut off by the write timeout: %v", err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || string(body) != "read" {
		t.Errorf("body = %q, %v", body, err)
	}
}
