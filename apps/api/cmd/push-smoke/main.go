// Command push-smoke sends one diagnostic per app from a standalone ECS task.
package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"time"

	"github.com/homechef/api/services"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func main() {
	if os.Getenv("ENVIRONMENT") != "production" || os.Getenv("PUSH_VAULT_KEY") == "" {
		os.Exit(1)
	}
	dsn := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(os.Getenv("DB_USER"), os.Getenv("DB_PASSWORD")),
		Host:     net.JoinHostPort(os.Getenv("DB_HOST"), os.Getenv("DB_PORT")),
		Path:     os.Getenv("DB_NAME"),
		RawQuery: "sslmode=verify-full&connect_timeout=5&default_transaction_read_only=on",
	}
	db, err := gorm.Open(postgres.Open(dsn.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		os.Exit(1)
	}
	// Two decimal digits let CI report both outcomes without reading production logs.
	code := 0
	for _, app := range []string{"customer", "vendor"} {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		err := services.CheckMobilePush(db.WithContext(ctx), app)
		cancel()
		code *= 10
		switch {
		case err == nil:
			fmt.Println(app, "accepted by FCM")
		case errors.Is(err, services.ErrNoPushRegistration):
			code += 2
		default:
			code += 3
		}
	}
	os.Exit(code)
}
