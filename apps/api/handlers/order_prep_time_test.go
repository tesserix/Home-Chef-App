package handlers

import "testing"

func TestOrderPrepMinutes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		kitchen string
		items   []int
		want    int
	}{
		{"fresh thali", "30min", []int{60}, 60},
		{"shorter than kitchen default", "60 min", []int{15, 20}, 20},
		{"longest first", "15 min", []int{60, 20, 45}, 60},
		{"longest last", "15 min", []int{20, 45, 60}, 60},
		{"parallel dishes", "30 min", []int{60, 60}, 60},
		{"missing time uses kitchen", "1 hour", []int{15, 0}, 60},
		{"invalid time uses kitchen range", "30-45 min", []int{-1}, 45},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := 0
			for _, minutes := range tc.items {
				got = orderPrepMinutes(got, minutes, tc.kitchen)
			}
			if got != tc.want {
				t.Fatalf("got %d minutes, want %d", got, tc.want)
			}
		})
	}
}
