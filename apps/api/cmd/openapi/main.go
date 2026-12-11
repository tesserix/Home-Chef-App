// Command openapi exports registered routes without connecting to a datastore.
package main

import (
	"bytes"
	"flag"
	"log"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/homechef/api/config"
	"github.com/homechef/api/internal/apidocs"
	"github.com/homechef/api/routes"
)

func main() {
	server := flag.String("server", "https://api.homechef-dev.tesserix.app", "development HTTPS origin")
	output := flag.String("output", "openapi.json", "output path")
	flag.Parse()
	gin.SetMode(gin.ReleaseMode)
	// This deterministic, non-production key only allows route construction.
	// No server is started and no request is made with this configuration.
	config.AppConfig = &config.Config{Environment: "production", StorageProvider: "s3", BFFInternalHMACKey: bytes.Repeat([]byte{1}, 32), BFFAuthTSWindow: time.Minute}
	var registered []apidocs.Route
	for _, route := range routes.SetupRouter().Routes() {
		registered = append(registered, apidocs.Route{Method: route.Method, Path: route.Path, Handler: route.Handler})
	}
	raw, err := apidocs.Generate(registered, *server)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*output, append(raw, '\n'), 0644); err != nil {
		log.Fatal(err)
	}
}
