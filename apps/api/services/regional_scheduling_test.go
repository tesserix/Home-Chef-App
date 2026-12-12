package services

import (
	"github.com/homechef/api/models"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestRegionalScheduling(t *testing.T) {
	for _, tc := range []struct {
		zone           string
		summer, winter int
	}{
		{"Asia/Kolkata", 19800, 19800}, {"Australia/Sydney", 39600, 36000},
		{"Australia/Melbourne", 39600, 36000}, {"Australia/Brisbane", 36000, 36000},
		{"Australia/Adelaide", 37800, 34200}, {"Australia/Darwin", 34200, 34200},
		{"Australia/Perth", 28800, 28800}, {"Australia/Hobart", 39600, 36000},
		{"Pacific/Auckland", 46800, 43200}, {"Pacific/Chatham", 49500, 45900},
	} {
		t.Run(tc.zone, func(t *testing.T) {
			loc, err := time.LoadLocation(tc.zone)
			require.NoError(t, err)
			for i, month := range []time.Month{time.January, time.July} {
				now := time.Date(2026, month, 12, 6, 0, 0, 0, loc)
				slots := BuildSuggestedFulfillmentTimes(nil, nil, 30, now, 3, loc)
				require.Len(t, slots, 3)
				_, offset := slots[0].At.Zone()
				want := tc.summer
				if i == 1 {
					want = tc.winter
				}
				require.Equal(t, want, offset)
				require.Equal(t, "8:00 am", slots[0].Label)
				require.Equal(t, "Today", slots[0].Day)
				require.Equal(t, now.Format("2006-01-02"), CapacityDay(slots[0].At, loc).Format("2006-01-02"))
				require.False(t, IsPastCutoff("07:00", now, loc))
				require.True(t, IsPastCutoff("06:00", now, loc))
				require.True(t, ChefOpenAt([]models.ChefSchedule{{DayOfWeek: int(now.Weekday()), OpenTime: "08:00", CloseTime: "10:00"}}, slots[0].At, loc))
				cap := &models.ChefCapacitySettings{SlotsEnabled: true, LunchSlotStart: "12:00", LunchSlotEnd: "14:00"}
				at, day, err := ResolveSlotSchedule(cap, "lunch", now.Format("2006-01-02"), now, loc)
				require.NoError(t, err)
				require.Equal(t, 12, at.In(loc).Hour())
				require.Equal(t, day, CapacityDay(at, loc))
			}
		})
	}
}

func TestRegionalAvailabilityUsesKitchenTime(t *testing.T) {
	chef := &models.ChefProfile{IsActive: true, AcceptingOrders: true, Timezone: "Pacific/Auckland", PayoutCountry: "NZ"}
	loc, err := time.LoadLocation(chef.Timezone)
	require.NoError(t, err)
	now := time.Date(2026, time.July, 20, 20, 0, 0, 0, loc)
	cap := &models.ChefCapacitySettings{CutoffEnabled: true, DinnerCutoff: "19:00"}
	require.False(t, ComputeChefAvailability(chef, nil, cap, now).Orderable)
}
