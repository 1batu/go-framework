package laraveltest_test

import (
	"context"
	"strings"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/httpclient"
	"github.com/laravel/go-framework/httpclienttest"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/queue"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

// alerts posts alerts to a webhook with a client that sends with the
// application's.
type alerts struct {
	URL   string
	Tries int
	HTTP  *httpclient.Client
}

func (a alerts) post(ctx context.Context, text string) error {
	_, err := a.HTTP.JSON(map[string]any{"text": text, "tries": a.Tries}).Post(ctx, a.URL)

	return err
}

type appServices struct {
	Alerts alerts
}

// servicesFrom is the application's services.From.
func servicesFrom(ctx context.Context) *appServices {
	return laravel.ServicesOf[*appServices](ctx)
}

func newServices(env *config.Env, app *laravel.App) appServices {
	return appServices{Alerts: alerts{
		URL:   env.String("ALERTS_URL", "https://alerts.example.com/default"),
		Tries: env.Int("ALERTS_TRIES", 1),
		HTTP:  httpclient.EnsureSuccessful(),
	}}
}

func alerting() laravel.Options {
	return laravel.Options{
		Services: laravel.BuildServices(newServices),
		Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Post("/alerts", func(r *web.Request) *web.Response {
				if err := servicesFrom(r).Alerts.post(r, "down"); err != nil {
					return web.Fail(err)
				}

				return web.NoContent()
			})
		}},
	}
}

func TestTheApplicationsServicesAreBuiltFromTheTestsEnvironment(t *testing.T) {
	hooks := httpclienttest.New(t).Respond("*", httpclienttest.Status(200)).PreventStrayRequests()
	client := laraveltest.New(t, alerting(), hooks)

	client.PostJSON("/api/alerts", nil).AssertNoContent()

	hooks.AssertSent(func(req *httpclienttest.Request) bool {
		return req.URL == "https://alerts.example.com/default" && req.Data()["text"] == "down"
	})

	hooks = httpclienttest.New(t).Respond("*", httpclienttest.Status(200)).PreventStrayRequests()
	client = laraveltest.New(t, alerting(), hooks, laraveltest.Env(map[string]string{
		"ALERTS_URL":   "https://hooks.example.com/ops",
		"ALERTS_TRIES": "3",
	}))

	client.PostJSON("/api/alerts", nil).AssertNoContent()

	hooks.AssertSent(func(req *httpclienttest.Request) bool {
		return req.URL == "https://hooks.example.com/ops" && req.Data()["tries"] == float64(3)
	})
}

func TestServicesChangesOneOfTheBuiltServices(t *testing.T) {
	hooks := httpclienttest.New(t).Respond("*", httpclienttest.Status(200)).PreventStrayRequests()
	client := laraveltest.New(t, alerting(), hooks, laraveltest.Services(func(s *appServices) {
		s.Alerts.URL = "https://hooks.example.com/test"
	}))

	client.PostJSON("/api/alerts", nil).AssertNoContent()

	hooks.AssertSent(func(req *httpclienttest.Request) bool {
		return req.URL == "https://hooks.example.com/test" && req.Data()["tries"] == float64(1)
	})
}

func TestAnInvalidVariableThatTheServicesReadStopsTheApplication(t *testing.T) {
	options := alerting()
	options.Config = laraveltest.Config()
	options.Env = config.NewEnv(map[string]string{"ALERTS_TRIES": "many"})

	_, err := laravel.New(options)
	if err == nil || !strings.Contains(err.Error(), "ALERTS_TRIES") {
		t.Errorf("laravel.New returned %v, want an error that names ALERTS_TRIES", err)
	}
}

// alertJob posts an alert through the application's services.
type alertJob struct {
	Text string
}

func (j alertJob) Handle(ctx context.Context) error {
	return servicesFrom(ctx).Alerts.post(ctx, j.Text)
}

func TestAttemptRunsAJobOnTheTestsApplication(t *testing.T) {
	hooks := httpclienttest.New(t).Respond("*", httpclienttest.Status(200)).PreventStrayRequests()
	options := alerting()
	options.Jobs = []any{alertJob{}}
	client := laraveltest.New(t, options, hooks)

	client.Attempt(alertJob{Text: "Billing API is down"}).AssertSucceeded()

	hooks.AssertSent(func(req *httpclienttest.Request) bool {
		return req.Data()["text"] == "Billing API is down"
	})

	failing := laraveltest.New(t, options, httpclienttest.New(t).Respond("*", httpclienttest.Status(500)))
	failing.Attempt(alertJob{Text: "Billing API is down"}).AssertFailed()
}

func TestQueueSendsJobsToTheNamedConnectionInPlaceOfSync(t *testing.T) {
	options := alerting()
	options.Jobs = []any{alertJob{}}

	synced := httpclienttest.New(t).Respond("*", httpclienttest.Status(200))
	client := laraveltest.New(t, options, synced)
	if _, err := queue.Dispatch(client.Context(), alertJob{Text: "Billing API is down"}); err != nil {
		t.Fatal(err)
	}
	synced.AssertSentCount(1)

	discarded := httpclienttest.New(t).Respond("*", httpclienttest.Status(200))
	client = laraveltest.New(t, options, discarded, laraveltest.Queue("discard"))
	if _, err := queue.Dispatch(client.Context(), alertJob{Text: "Billing API is down"}); err != nil {
		t.Fatal(err)
	}
	discarded.AssertNothingSent()
}

func TestConfigureChangesTheTestConfiguration(t *testing.T) {
	options := laravel.Options{Configure: func(cfg *config.Config, env *config.Env) {
		cfg.Filesystems.Disks["documents"] = config.LocalDisk{Root: env.String("DOCUMENTS_ROOT", "storage/app/documents")}
	}}

	client := laraveltest.New(t, options, laraveltest.Env(map[string]string{"DOCUMENTS_ROOT": "storage/app/contracts"}))

	cfg := config.From(client.Context())
	if cfg.App.Env != config.Testing {
		t.Errorf("the environment is %q, want %q", cfg.App.Env, config.Testing)
	}
	if disk, ok := cfg.Filesystems.Disks["documents"].(config.LocalDisk); !ok || disk.Root != "storage/app/contracts" {
		t.Errorf("the documents disk is %#v, want a local disk rooted at storage/app/contracts", cfg.Filesystems.Disks["documents"])
	}
}

func TestAnInvalidVariableThatConfigureReadsStopsTheApplication(t *testing.T) {
	options := laravel.Options{
		Config: laraveltest.Config(),
		Env:    config.NewEnv(map[string]string{"REPORTING_POOL": "many"}),
		Configure: func(cfg *config.Config, env *config.Env) {
			cfg.Database.Connections = map[string]config.Connection{"reporting": {MaxConnections: env.Int("REPORTING_POOL", 10)}}
		},
	}

	_, err := laravel.New(options)
	if err == nil || !strings.Contains(err.Error(), "REPORTING_POOL") {
		t.Errorf("laravel.New returned %v, want an error that names REPORTING_POOL", err)
	}
}
