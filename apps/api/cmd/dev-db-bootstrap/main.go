package main

import (
	"context"
	"flag"
	"fmt"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/homechef/api/internal/devbootstrap"
	"github.com/jackc/pgx/v5"
	"log"
	"os"
	"time"
)

func main() {
	apply := flag.Bool("apply", false, "create the specifically approved HomeChef development database and role")
	flag.Parse()
	if !*apply {
		fmt.Println("Planned: create homechef_development and homechef_app on development-shared-postgres; no changes made. Initial API schema migrations require explicit approval before the service is started.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatal("could not load AWS workload identity")
	}
	identity, err := sts.NewFromConfig(awsCfg).GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil || identity.Account == nil || *identity.Account != "737498657979" {
		log.Fatal("refusing database mutation outside the verified development AWS account")
	}
	cfg, err := pgx.ParseConfig("")
	if err != nil {
		log.Fatal("invalid administrator database configuration")
	}
	if cfg.Host != "development-shared-postgres.cjyq4ycy6k97.ap-south-1.rds.amazonaws.com" || cfg.Database != "postgres" || cfg.TLSConfig == nil || cfg.TLSConfig.InsecureSkipVerify || cfg.TLSConfig.ServerName != cfg.Host {
		log.Fatal("database bootstrap requires the exact shared development RDS endpoint and verified TLS")
	}
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		log.Fatal("could not connect to shared development RDS using the dedicated bootstrap identity")
	}
	defer conn.Close(ctx)
	if err := devbootstrap.Apply(ctx, conn, cfg, os.Getenv("HOMECHEF_APP_DB_PASSWORD")); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Verified isolated HomeChef development database and application role; no other database was migrated.")
}
