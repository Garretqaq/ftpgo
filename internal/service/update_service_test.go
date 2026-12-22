package service

import (
	"testing"
	"time"

	"ftpgo/internal/store"
)

func TestCheckIntervalClampsUnsafeValues(t *testing.T) {
	cases := []struct {
		in   string
		want time.Duration
	}{
		{"", store.UpdateCheckIntervalDuration("")},
		{"24h", 24 * time.Hour},
		{"1h", time.Hour},
		{"5m", store.UpdateCheckIntervalDuration("")}, // too frequent
		{"nonsense", store.UpdateCheckIntervalDuration("")},
		{"1000h", 30 * 24 * time.Hour}, // capped
	}
	for _, tc := range cases {
		if got := store.UpdateCheckIntervalDuration(tc.in); got != tc.want {
			t.Errorf("UpdateCheckIntervalDuration(%q) = %s, want %s", tc.in, got, tc.want)
		}
	}
}
