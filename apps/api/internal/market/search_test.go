package market

import (
	"testing"
)

func TestMarketEvidence(t *testing.T) {
	q := MarketQuery{"chicken curry", "pune", 250}
	if !q.Public() || (MarketQuery{"alice 123", "pune", 250}).Public() {
		t.Fatal("unsafe search")
	}
	if quote(q, "Pune chicken curry 250 gm ₹250") != 250 || quote(q, "Pune chicken curry 500 g ₹250") != 0 || quote(q, "chicken curry 250 g ₹250") != 0 {
		t.Fatal("mismatch")
	}
}
