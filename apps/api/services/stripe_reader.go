package services

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"

	"github.com/homechef/api/models"
	"gorm.io/gorm"
)

const StripeReaderMethod = "stripe_reader"

var readerID = regexp.MustCompile(`^tmr_[a-zA-Z0-9]{1,100}$`)

// StripeReaderFor resolves a platform-assigned smart reader, never a client-supplied ID.
func StripeReaderFor(db *gorm.DB, chef *models.ChefProfile) string {
	if chef.PayoutCountry != "AU" || !chef.StripeChargesEnabled || chef.StripeAccountID == "" {
		return ""
	}
	mode := models.NormalizeMode(chef.Mode)
	if mode != models.ChefModeTest && !MarketLiveEnabled(db, "AU") {
		return ""
	}
	var setting models.PlatformSettings
	key := "stripe.AU.reader." + mode + "." + chef.ID.String()
	if err := db.Where("key = ?", key).Take(&setting).Error; err != nil || !readerID.MatchString(setting.Value) {
		return ""
	}
	return setting.Value
}

// SendToReader starts one Terminal action. Only a verified intent can settle the order.
func (c *StripeClient) SendToReader(ctx context.Context, reader, intent string) error {
	if !readerID.MatchString(reader) || intent == "" {
		return errors.New("invalid reader request")
	}
	form := url.Values{"payment_intent": {intent}}
	body, err := c.doFormRequestContext(ctx, "POST", "/terminal/readers/"+reader+"/process_payment_intent", form, "reader-"+reader+"-"+intent)
	if err != nil {
		return err
	}
	var response struct {
		ID       string `json:"id"`
		Livemode bool   `json:"livemode"`
		Action   struct {
			Status  string `json:"status"`
			Process struct {
				Intent string `json:"payment_intent"`
			} `json:"process_payment_intent"`
		} `json:"action"`
	}
	if json.Unmarshal(body, &response) != nil || response.ID != reader || response.Livemode == c.IsTestMode() ||
		response.Action.Process.Intent != intent || (response.Action.Status != "in_progress" && response.Action.Status != "succeeded") {
		return errors.New("terminal action not confirmed")
	}
	return nil
}
