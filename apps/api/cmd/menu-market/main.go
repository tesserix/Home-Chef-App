// ECS worker. SQS messages are wake-ups only, never job data.
package main

import (
	"context"
	"database/sql"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/homechef/api/internal/market"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	queue := os.Getenv("MENU_MARKET_QUEUE_URL")
	dsn := os.Getenv("DATABASE_URL")
	if queue == "" || (dsn == "" && os.Getenv("PGHOST") == "") {
		log.Fatal("market worker configuration missing")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		log.Fatal("invalid worker database configuration")
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		log.Fatal("AWS configuration unavailable")
	}
	client := sqs.NewFromConfig(cfg)
	for ctx.Err() == nil {
		batch, err := client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{QueueUrl: aws.String(queue), MaxNumberOfMessages: 1, WaitTimeSeconds: 20, VisibilityTimeout: 120})
		if err != nil {
			log.Print("market queue receive failed")
			time.Sleep(2 * time.Second)
			continue
		}
		for _, message := range batch.Messages {
			tick, stop := context.WithTimeout(ctx, 95*time.Second)
			err = market.Tick(tick, db)
			stop()
			if err != nil {
				log.Print("market tick failed")
				continue
			}
			if _, err = client.DeleteMessage(ctx, &sqs.DeleteMessageInput{QueueUrl: aws.String(queue), ReceiptHandle: message.ReceiptHandle}); err != nil {
				log.Print("market queue acknowledgement failed")
			}
		}
	}
}
