package date_test

import (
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
			if got := date.ForHumans(now.Add(offset)); got != want {
				t.Errorf("ForHumans(now%+v) = %q, want %q", offset, got, want)
			}
		}
	})
}
