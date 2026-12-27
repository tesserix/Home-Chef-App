package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/homechef/api/migrations"
	"github.com/jackc/pgx/v5"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "apply-development-20261227000001" ||
		os.Getenv("AWS_REGION") != "ap-south-1" || os.Getenv("PGPASSWORD") == "" {
		log.Fatal("missing development migration parameters")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, "host=development-shared-postgres.cjyq4ycy6k97.ap-south-1.rds.amazonaws.com port=5432 dbname=homechef_development user=homechef_app sslmode=verify-full sslrootcert=/app/certs/rds-global-bundle.pem")
	if err != nil {
		log.Fatal("development database connection failed")
	}
	defer conn.Close(ctx)
	if err := migrations.ApplyDevelopmentDocket(ctx, conn); err != nil {
		log.Fatal("docket migration failed, check database identity, existing schema and locks")
	}
	log.Print("development docket migration 20261227000001 verified")
}
