package laraveltest_test

import (
	"testing"
	"time"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/date"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

// clockPage shows the application's time.
func clockPage() laravel.Options {
	return laravel.Options{Routes: laravel.Routes{Web: func(route *routing.Router, _ *config.Config) {
		route.Get("/now", func(r *web.Request) *web.Response {
			return web.Text(date.Now(r).Format(time.RFC3339Nano) + " " + date.Today(r).Format(time.RFC3339))
		})
	}}}
}

func TestTravelMovesTheApplicationsTimeAndStopsIt(t *testing.T) {
	client := laraveltest.New(t, clockPage())
	other := laraveltest.New(t, clockPage())
	at := time.Date(2030, time.March, 4, 15, 30, 45, 500, time.UTC)

	client.TravelTo(at).Get("/now").AssertSee("2030-03-04T15:30:45.0000005Z 2030-03-04T00:00:00Z")
	if got := date.Now(client.Context()); !got.Equal(at) {
		t.Errorf("after TravelTo, the time is %s", got)
	}

	client.Travel(25 * time.Hour).Get("/now").AssertSee("2030-03-05T16:30:45.0000005Z 2030-03-05T00:00:00Z")

	if got := date.Now(other.Context()); got.Year() == 2030 {
		t.Errorf("traveling moved another application's time to %s", got)
	}

	if got := date.Now(client.TravelBack().Context()); time.Since(got).Abs() > time.Minute {
		t.Errorf("after TravelBack, the time is %s", got)
	}
}

func TestFreezeStopsTheTime(t *testing.T) {
	client := laraveltest.New(t, clockPage())

	frozen := date.Now(client.Freeze().Context())
	time.Sleep(2 * time.Millisecond)
	if got := date.Now(client.Context()); !got.Equal(frozen) {
		t.Errorf("the frozen time moved from %s to %s", frozen, got)
	}

	second := date.Now(client.FreezeSecond().Context())
	if second.Nanosecond() != 0 || second.Unix() != frozen.Unix() {
		t.Errorf("FreezeSecond stopped at %s, want the start of %s's second", second, frozen)
	}
}

func TestDateNowNeedsTheApplication(t *testing.T) {
	defer func() {
		if recovered := recover(); recovered == nil {
			t.Error("date.Now didn't panic without the application")
		}
	}()

	date.Now(t.Context())
}
