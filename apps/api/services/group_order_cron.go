package services

import (
	"context"
	"log"
	"time"

	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
)

// group_order_cron.go expires abandoned open group carts past their TTL (#46).
const groupOrderSweepInterval = 30 * time.Minute

// StartGroupOrderCron is the in-process ticker.
func StartGroupOrderCron(ctx context.Context) {
	go func() {
		runGroupOrderSweep(ctx)
		t := time.NewTicker(groupOrderSweepInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				log.Println("group-order-sweep: shutting down on ctx cancel")
				return
			case <-t.C:
				runGroupOrderSweep(ctx)
			}
		}
	}()
	log.Println("group-order-sweep: cron started (interval=30m)")
}

func runGroupOrderSweep(_ context.Context) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("group-order-sweep: panic recovered: %v", r)
		}
	}()
	res := database.DB.Model(&models.GroupOrder{}).
		Where("status = ? AND expires_at <= ?", models.GroupOrderOpen, time.Now()).
		Update("status", models.GroupOrderExpired)
	if res.Error != nil {
		log.Printf("group-order-sweep: expire query failed: %v", res.Error)
		return
	}
	if res.RowsAffected > 0 {
		log.Printf("group-order-sweep: expired %d abandoned open carts", res.RowsAffected)
	}
}
