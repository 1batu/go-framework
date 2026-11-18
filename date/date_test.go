package date_test

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/laravel/go-framework/date"
)

func TestForHumans(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		tests := map[time.Duration]string{
			0:                            "just now",
			-61 * time.Second:            "1 minute ago",
			-3 * time.Minute:             "3 minutes ago",
			2*time.Hour + 30*time.Minute: "in 2 hours",
			-25 * time.Hour:              "1 day ago",
			-9 * 24 * time.Hour:          "1 week ago",
			-45 * 24 * time.Hour:         "1 month ago",
			-400 * 24 * time.Hour:        "1 year ago",
		}
		for offset, want := range tests {
			if got := date.ForHumans(context.Background(), now.Add(offset)); got != want {
				t.Errorf("ForHumans(now%+v) = %q, want %q", offset, got, want)
			}
		}
	})
}

func TestDurationForHumans(t *testing.T) {
	tests := map[time.Duration]string{
		0:                      "less than a second",
		999 * time.Millisecond: "less than a second",
		45 * time.Second:       "45 seconds",
		61 * time.Second:       "1 minute",
		-4 * time.Minute:       "4 minutes",
		90 * time.Minute:       "1 hour",
		15 * 24 * time.Hour:    "2 weeks",
	}
	for d, want := range tests {
		if got := date.DurationForHumans(d); got != want {
			t.Errorf("DurationForHumans(%v) = %q, want %q", d, got, want)
		}
	}
}
