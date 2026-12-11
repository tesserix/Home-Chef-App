package main

import (
	"bytes"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRequestLogOmitsOAuthCodesAndQuerySecrets(t *testing.T) {
	previous := gin.DefaultWriter
	defer func() { gin.DefaultWriter = previous }()
	var output bytes.Buffer
	gin.DefaultWriter = &output
	router := newRouter()
	router.GET("/auth/callback", func(c *gin.Context) { c.Status(204) })
	router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/auth/callback?code=private-code&state=private-state", nil))
	require.NotContains(t, output.String(), "private-code")
	require.NotContains(t, output.String(), "private-state")
	require.Contains(t, output.String(), "/auth/callback")
	require.Contains(t, output.String(), "204")
}
