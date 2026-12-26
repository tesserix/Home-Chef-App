package handlers

import "testing"

func TestMenuReviewPrice(t *testing.T) {
	for _, tc := range []struct {
		country string
		price   float64
		want    string
	}{
		{"AU", 15.50, "AUD 15.50"},
		{"NZ", 1.25, "NZD 1.25"},
		{"JP", 500, "JPY 500"},
		{"IN", 149.50, "INR 149.50"},
	} {
		if got := menuReviewPrice(tc.country, tc.price); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.country, got, tc.want)
		}
	}
}
