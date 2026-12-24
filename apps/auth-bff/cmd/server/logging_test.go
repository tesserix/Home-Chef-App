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

func TestAccessLogsExcludeDynamicPaths(t *testing.T) {
	previous := gin.DefaultWriter
	defer func() { gin.DefaultWriter = previous }()
	var out bytes.Buffer
	gin.DefaultWriter = &out
	router := newRouter()
	router.GET("/api/*path", func(c *gin.Context) { c.Status(204) })
	for _, path := range []string{"/api/chef/private-name", "/unknown/private-name"} {
		router.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
	}
	require.NotContains(t, out.String(), "private-name")
}
