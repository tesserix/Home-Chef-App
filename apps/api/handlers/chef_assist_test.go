package handlers

import (
	"testing"

	"github.com/homechef/api/models"
)

func TestChefParity(t *testing.T) {
	chef := models.ChefProfile{PayoutCountry: "IN"}
	good := PriceReview{Reason: "Family portion serves four adults", Acknowledged: true}
	if !validReview(chef, 499.99, nil) || validReview(chef, 500, nil) || !validReview(chef, 500, &good) {
		t.Fatal("parity boundary")
	}
	good.Acknowledged = false
	if validReview(chef, 501, &good) {
		t.Fatal("missing acknowledgement")
	}
	good.Acknowledged = true
	good.Reason = "aaaaaaaaaaaaaaaaaaaaaaaa"
	if validReview(chef, 501, &good) {
		t.Fatal("filler reason")
	}
	chef.SellsBakery = true
	if !validReview(chef, 2499, nil) || validReview(chef, 2500, nil) {
		t.Fatal("bakery boundary")
	}
	chef.PayoutCountry = "AU"
	if !validReview(chef, 3000, nil) {
		t.Fatal("INR applied outside India")
	}
}

func TestPortionGrams(t *testing.T) {
	for s, want := range map[string]int{"250 Gm": 250, "250g": 250, "0.25 kg": 250, "250 ml": 0, "2 x 250 g": 0, "250": 0, "-25 g": 0} {
		if grams(s) != want {
			t.Errorf("wrong weight for %s", s)
		}
	}
}

func TestPriceReviewTransition(t *testing.T) {
	t.Setenv("FE3DR_LEGACY_PRICE_CLIENTS", "true")
	evidence, ok := checkPrice(nil, models.ChefProfile{PayoutCountry: "IN"}, 650, nil)
	if !ok || evidence["legacyClient"] != true || evidence["retentionRiskAcknowledged"] != false {
		t.Fatal(evidence)
	}
}
