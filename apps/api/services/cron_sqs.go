package services

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

const jobWorkers = 3

type jobQueue interface {
	ReceiveMessage(context.Context, *sqs.ReceiveMessageInput, ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error)
	DeleteMessage(context.Context, *sqs.DeleteMessageInput, ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error)
}

// startJobConsumers runs the jobs EventBridge Scheduler puts on the queue.
func startJobConsumers(ctx context.Context, queueURL string) error {
	cfg, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		return fmt.Errorf("load aws config: %w", err)
	}
	q := sqs.NewFromConfig(cfg)
	for range jobWorkers {
		go consumeJobs(ctx, q, queueURL)
	}
	return nil
}

func consumeJobs(ctx context.Context, q jobQueue, queueURL string) {
	for ctx.Err() == nil {
		out, err := q.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
			QueueUrl: aws.String(queueURL), MaxNumberOfMessages: 1, WaitTimeSeconds: 20,
		})
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("jobs: receive failed: %v", err)
				time.Sleep(5 * time.Second)
			}
			continue
		}
		for _, m := range out.Messages {
			handleJobMessage(ctx, q, queueURL, m, RunCronJob)
		}
	}
}

// An undeleted message is redelivered, then moved to the dead-letter queue.
func handleJobMessage(ctx context.Context, q jobQueue, queueURL string, m types.Message, run func(context.Context, string) error) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("jobs: panic running %s: %v", aws.ToString(m.Body), r)
		}
	}()
	var job struct {
		Name string `json:"job"`
	}
	if err := json.Unmarshal([]byte(aws.ToString(m.Body)), &job); err != nil {
		log.Printf("jobs: unreadable message: %v", err)
		return
	}
	if err := run(ctx, job.Name); err != nil {
		log.Printf("jobs: %s failed: %v", job.Name, err)
		return
	}
	if _, err := q.DeleteMessage(ctx, &sqs.DeleteMessageInput{QueueUrl: aws.String(queueURL), ReceiptHandle: m.ReceiptHandle}); err != nil {
		log.Printf("jobs: delete %s failed: %v", job.Name, err)
	}
}
