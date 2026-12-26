package handlers

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/homechef/api/database"
	"github.com/homechef/api/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errCheckoutChanged = errors.New("checkout details changed")

type orderClaim struct {
	buyer  uuid.UUID
	key    string
	digest string
}

func checkoutClaim(buyer uuid.UUID, request CreateOrderRequest) (orderClaim, error) {
	if request.CheckoutID == nil {
		return orderClaim{}, nil
	}
	if *request.CheckoutID == uuid.Nil || buyer == uuid.Nil {
		return orderClaim{}, errors.New("invalid checkout identity")
	}
	data, err := json.Marshal(request)
	if err != nil {
		return orderClaim{}, err
	}
	return orderClaim{
		buyer:  buyer,
		key:    fmt.Sprintf("%x", sha256.Sum256([]byte(buyer.String()+":"+request.CheckoutID.String()))),
		digest: fmt.Sprintf("%x", sha256.Sum256(data)),
	}, nil
}

// The unique claim commits with the order, inventory changes and outbox.
// A failed transaction leaves no claim for a later retry to trip over.
func (claim orderClaim) reserve(tx *gorm.DB, id uuid.UUID) (bool, error) {
	if claim.key == "" {
		return true, nil
	}
	result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&models.ProcessedEvent{
		Consumer: "order-checkout", MsgID: claim.key, Subject: claim.digest + ":" + id.String(),
	})
	return result.RowsAffected == 1, result.Error
}

func (claim orderClaim) lookup(db *gorm.DB) (uuid.UUID, error) {
	var row models.ProcessedEvent
	err := db.Where("consumer = ? AND msg_id = ?", "order-checkout", claim.key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return uuid.Nil, nil
	}
	if err != nil {
		return uuid.Nil, err
	}
	digest, id, ok := strings.Cut(row.Subject, ":")
	if !ok || digest != claim.digest {
		return uuid.Nil, errCheckoutChanged
	}
	return uuid.Parse(id)
}

func (claim orderClaim) replay(c *gin.Context, required bool) bool {
	if claim.key == "" {
		return false
	}
	db := database.DB.WithContext(c.Request.Context())
	id, err := claim.lookup(db)
	if errors.Is(err, errCheckoutChanged) {
		c.JSON(http.StatusConflict, gin.H{"error": "Checkout already used for a different order"})
		return true
	}
	if err == nil && id == uuid.Nil && !required {
		return false
	}
	var order models.Order
	if err != nil || id == uuid.Nil || db.Preload("Items").Where("id = ? AND customer_id = ?", id, claim.buyer).First(&order).Error != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Unable to confirm checkout. Retry with the same checkout ID."})
		return true
	}
	c.JSON(http.StatusOK, orderPhotos(c, order.ToResponse(), order))
	return true
}
