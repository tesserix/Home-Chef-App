package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/google/uuid"
	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
	"github.com/homechef/api/services"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type docketJob struct {
	ID       uuid.UUID `json:"id"`
	Revision int64     `json:"revision"`
}

func StartDocketWorker(ctx context.Context) {
	start, work := os.Getenv("DOCKET_START_QUEUE"), os.Getenv("DOCKET_WORK_QUEUE")
	if start == "" || work == "" {
		return
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		log.Print("docket: AWS configuration unavailable")
		return
	}
	q := sqs.NewFromConfig(cfg)
	go func() {
		tick := time.NewTicker(3 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if err := dispatchDocket(ctx, q, start); err != nil {
					log.Print("docket: dispatch failed")
				}
			}
		}
	}()
	go func() {
		for ctx.Err() == nil {
			out, err := q.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
				QueueUrl: &work, WaitTimeSeconds: 20, MaxNumberOfMessages: 1,
			})
			if err != nil {
				log.Print("docket: queue unavailable")
				time.Sleep(5 * time.Second)
				continue
			}
			for _, m := range out.Messages {
				var job docketJob
				if json.Unmarshal([]byte(aws.ToString(m.Body)), &job) != nil || job.ID == uuid.Nil ||
					processDocket(ctx, job) != nil {
					log.Print("docket: work deferred")
					continue
				}
				if _, err := q.DeleteMessage(ctx, &sqs.DeleteMessageInput{QueueUrl: &work, ReceiptHandle: m.ReceiptHandle}); err != nil {
					log.Print("docket: acknowledgement failed")
				}
			}
		}
	}()
	go func() {
		tick := time.NewTicker(time.Hour)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if err := database.DB.WithContext(ctx).Exec(`
					WITH expired AS (
					  UPDATE vendor_dockets SET state='expired', plan='{"items":[]}', revision=revision+1
					  WHERE state NOT IN ('expired','running','delegated') AND updated_at < now()-interval '30 days'
					  RETURNING id
					) DELETE FROM docket_photos WHERE docket_id IN (SELECT id FROM expired)`).Error; err != nil {
					log.Print("docket: expiry deferred")
				}
			}
		}
	}()
}

// The running row is the transactional outbox. A crash after claiming a row
// or an execution lost between queues becomes eligible again after the lease.
func dispatchDocket(ctx context.Context, q *sqs.Client, queue string) error {
	send := false
	var d vendorDocket
	err := database.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("state IN ('running','delegated') AND next_at <= now()").Order("next_at").First(&d).Error
		if err != nil {
			return err
		}
		if d.Attempts >= 3 || !d.authorized(d.Scope, time.Now()) {
			return d.cancelWork(tx, "Permission expired or a step failed. Reopen your setup to continue.")
		}
		active, err := d.ownerActive(tx)
		if err != nil {
			return err
		}
		if !active {
			return d.cancelWork(tx, "Setup stopped because your account is unavailable.")
		}
		if d.State == "delegated" {
			if waiting, err := d.waitForVerification(tx); waiting || err != nil {
				return err
			}
		}
		next := time.Now().Add(100 * time.Second)
		d.NextAt = &next
		d.Attempts++
		send = true
		return tx.Save(&d).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil || !send {
		return err
	}
	body, err := json.Marshal(docketJob{d.ID, d.Revision})
	if err != nil {
		return err
	}
	_, err = q.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: &queue, MessageBody: aws.String(string(body))})
	return err
}

func notifyDocket(tx *gorm.DB, d vendorDocket, message string) error {
	const title = "Fe3dr assisted setup"
	if err := tx.Create(&models.Notification{
		UserID: d.UserID, Type: "system", Title: title, Message: message,
		Data: `{"type":"vendor_setup"}`,
	}).Error; err != nil {
		return err
	}
	active, err := d.ownerActive(tx)
	if err != nil || !active {
		return err
	}
	// Keep prices, dish names and permission IDs off the lock screen. The
	// normal notification consumer applies vendor preferences and quiet hours.
	return services.EnqueueNotificationEvent(tx, services.NotificationEvent{
		UserID: d.UserID, Type: "push", Title: title,
		Message: "Your setup has an update. Open Fe3dr to check the next step.",
		Data: map[string]any{"type": "vendor_setup"},
	})
}

func processDocket(ctx context.Context, job docketJob) error {
	ctx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	db := database.DB.WithContext(ctx)
	var d vendorDocket
	err := db.Where("id = ? AND revision = ? AND state IN ('running','delegated')", job.ID, job.Revision).First(&d).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	active, err := d.ownerActive(db)
	if err != nil || !active || !d.authorized(d.Scope, time.Now()) {
		return err
	}
	if d.State == "delegated" {
		var chef models.ChefProfile
		if err := db.Where("user_id = ? AND is_verified AND is_active", d.UserID).First(&chef).Error; err != nil {
			return err
		}
		n := d.nextEligible(chef)
		if n < 0 || chef.IsTestMode() || !strings.EqualFold(services.CurrencyForCountry(chef.PayoutCountry), d.Plan.Currency) {
			return nil
		}
		return submitReviewedDish(ctx, db, &d, chef, n, nil)
	}
	brief := map[string]any{
		"notes": d.Plan.Notes,
		"grant": map[string]any{"subject": d.ID, "scope": d.Scope, "expires": d.ExpiresAt.Unix()},
	}
	if d.Plan.Step == 0 {
		var names []string
		for _, item := range d.Plan.Items {
			names = append(names, item.Name)
		}
		brief["kind"], brief["names"] = "kitchen", names
	} else {
		item := d.Plan.Items[d.Plan.Step-1]
		var p docketPhoto
		if err := db.Where("id = ? AND docket_id = ?", item.Photos[0], d.ID).First(&p).Error; err != nil {
			return err
		}
		brief["kind"], brief["names"], brief["photo"] = "dish", []string{item.Name}, p.JPEG
	}
	copy, err := writeDocket(ctx, brief)
	if err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var current vendorDocket
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&current, "id = ?", d.ID).Error; err != nil {
			return err
		}
		active, err := current.ownerActive(tx)
		if err != nil || !active {
			return err
		}
		if !current.accept(job.Revision, copy) {
			return nil
		}
		if current.State == "ready" {
			if err := notifyDocket(tx, current, "Your kitchen and menu drafts are ready for review."); err != nil {
				return err
			}
		}
		return current.persist(tx, job.Revision, d.GrantID, "completed")
	})
}

func writeDocket(ctx context.Context, brief map[string]any) (string, error) {
	endpoint, err := url.Parse(os.Getenv("CHEF_AGENT_URL"))
	token := os.Getenv("CHEF_AGENT_TOKEN")
	if err != nil || endpoint.Host == "" || token == "" || (endpoint.Scheme != "https" &&
		!(endpoint.Scheme == "http" && (endpoint.Hostname() == "127.0.0.1" || endpoint.Hostname() == "localhost"))) {
		return "", errDocket
	}
	body, err := json.Marshal(brief)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint.JoinPath("docket").String(), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", fmt.Errorf("docket agent returned %d", res.StatusCode)
	}
	var out struct {
		Description string `json:"description"`
	}
	dec := json.NewDecoder(io.LimitReader(res.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&out) != nil || dec.Decode(new(any)) != io.EOF || utf8.RuneCountInString(out.Description) < 50 || utf8.RuneCountInString(out.Description) > 300 {
		return "", errDocket
	}
	return out.Description, nil
}
