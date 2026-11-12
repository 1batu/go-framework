package laravel_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/broadcast"
	"github.com/laravel/go-framework/broadcasttest"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/db/sqlite"
	"github.com/laravel/go-framework/eventtest"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
	"github.com/laravel/go-framework/webtest"
)

// reverbConfig is a test configuration that broadcasts through Reverb, with
// a secret the tests sign with.
func reverbConfig() *config.Config {
	cfg := laraveltest.Config()
	cfg.Broadcasting.Connection = "reverb"
	reverb := cfg.Broadcasting.Connections["reverb"]
	reverb.AppID, reverb.Key, reverb.Secret = "app", "key", "secret"
	cfg.Broadcasting.Connections["reverb"] = reverb

	return cfg
}

func channelsApp(t *testing.T, cfg *config.Config, channels func(channel *routing.Channels)) *laraveltest.Client {
	t.Helper()

	return laraveltest.New(t, laravel.Options{Config: cfg, Routes: laravel.Routes{Channels: channels}})
}

func signed(message string) string {
	mac := hmac.New(sha256.New, []byte("secret"))
	mac.Write([]byte(message))

	return "key:" + hex.EncodeToString(mac.Sum(nil))
}

func subscribe(client *webtest.Client, channel string) *webtest.Response {
	return client.Post("/broadcasting/auth", url.Values{"socket_id": {"123.456"}, "channel_name": {channel}})
}

func TestAPrivateChannelsCallbackDecidesWhoSubscribes(t *testing.T) {
	var orders []string
	client := channelsApp(t, reverbConfig(), func(channel *routing.Channels) {
		channel.Private("orders.{order}", func(r *web.Request) (bool, error) {
			orders = append(orders, r.PathValue("order"))

			return r.PathValue("order") == "42", nil
		})
	})

	subscribe(client.Client, "private-orders.42").AssertOK().
		AssertHeader("Cache-Control", "no-store, private").
		AssertJSON(map[string]string{"auth": signed("123.456:private-orders.42")})
	subscribe(client.Client, "private-orders.7").AssertForbidden().AssertHeader("Cache-Control", "no-store, private")

	if want := []string{"42", "7"}; strings.Join(orders, ",") != strings.Join(want, ",") {
		t.Errorf("the callback saw the orders %v, want %v", orders, want)
	}
}

func TestAPresenceChannelsGrantCarriesItsMember(t *testing.T) {
	client := channelsApp(t, reverbConfig(), func(channel *routing.Channels) {
		channel.Presence("teams.{team}", func(r *web.Request) (*broadcast.Member, error) {
			if r.PathValue("team") != "7" {
				return nil, nil
			}

			return &broadcast.Member{ID: "1", Info: map[string]string{"name": "Taylor"}}, nil
		})
	})

	data := `{"user_id":"1","user_info":{"name":"Taylor"}}`
	client.PostJSON("/broadcasting/auth", map[string]string{"socket_id": "123.456", "channel_name": "presence-teams.7"}).
		AssertOK().
		AssertJSON(map[string]string{"auth": signed("123.456:presence-teams.7:" + data), "channel_data": data})
	subscribe(client.Client, "presence-teams.8").AssertForbidden()
}

func TestSubscriptionsThatNoCallbackAuthorizesAreRefused(t *testing.T) {
	called := false
	client := channelsApp(t, reverbConfig(), func(channel *routing.Channels) {
		channel.Private("orders.{order}", func(r *web.Request) (bool, error) {
			called = true

			return true, nil
		})
		channel.Private("users.{user}", func(r *web.Request) (bool, error) {
			_, err := r.PathInt("user")

			return true, err
		})
		channel.Private("missing.{id}", func(r *web.Request) (bool, error) {
			return true, &db.NotFoundError{Table: "orders"}
		})
	})

	for _, channel := range []string{
		"orders.42",                  // public channels need no authorization
		"presence-orders.42",         // registered as private, not presence
		"private-orders.42.items",    // more segments than the pattern
		"private-orders.",            // an empty parameter
		"private-encrypted-orders.4", // encrypted channels aren't supported
		"private-invoices.42",        // no pattern
		"private-users.taylor",       // a parameter that doesn't parse
		"private-missing.1",          // a parameter with no row
	} {
		subscribe(client.Client, channel).AssertForbidden()
	}
	if called {
		t.Error("the orders callback ran")
	}
}

func TestMalformedAuthorizationRequestsAreBadRequests(t *testing.T) {
	called := false
	client := channelsApp(t, reverbConfig(), func(channel *routing.Channels) {
		channel.Private("orders.{order}", func(r *web.Request) (bool, error) {
			called = true

			return true, nil
		})
	})

	client.Post("/broadcasting/auth", url.Values{"channel_name": {"private-orders.42"}}).AssertStatus(http.StatusBadRequest)
	client.Post("/broadcasting/auth", url.Values{"socket_id": {"123.456"}}).AssertStatus(http.StatusBadRequest)
	client.Post("/broadcasting/auth", url.Values{"socket_id": {"123"}, "channel_name": {"private-orders.42"}}).AssertStatus(http.StatusBadRequest)
	subscribe(client.Client, "private-orders 42").AssertStatus(http.StatusBadRequest)

	if called {
		t.Error("the callback ran for a malformed request")
	}
}

func TestACallbacksErrorFailsTheSubscription(t *testing.T) {
	failure := errors.New("the users table is gone")
	client := channelsApp(t, reverbConfig(), func(channel *routing.Channels) {
		channel.Private("orders.{order}", func(r *web.Request) (bool, error) {
			return false, failure
		})
	})

	subscribe(client.Client, "private-orders.42").AssertStatus(http.StatusInternalServerError).AssertReported(failure)
}

func TestOnlyAReverbConnectionGrantsSubscriptions(t *testing.T) {
	cfg := reverbConfig()
	cfg.Broadcasting.Connection = "log"
	client := channelsApp(t, cfg, func(channel *routing.Channels) {
		channel.Private("orders.{order}", func(r *web.Request) (bool, error) { return true, nil })
	})

	subscribe(client.Client, "private-orders.42").AssertForbidden()
}

func TestChannelsSignWithTheConnectionTheyAreVia(t *testing.T) {
	cfg := reverbConfig()
	cfg.Broadcasting.Connection = "log"
	client := channelsApp(t, cfg, func(channel *routing.Channels) {
		channel.Via("reverb")
		channel.Private("orders.{order}", func(r *web.Request) (bool, error) { return true, nil })
	})

	subscribe(client.Client, "private-orders.42").AssertOK().AssertJSON(map[string]string{"auth": signed("123.456:private-orders.42")})
}

func TestAuthorizationRunsTheWebMiddleware(t *testing.T) {
	client := channelsApp(t, reverbConfig(), func(channel *routing.Channels) {
		channel.Private("orders.{order}", func(r *web.Request) (bool, error) { return r.HasSession(), nil })
	})

	subscribe(client.Client, "private-orders.42").AssertOK()
	subscribe(client.Client.WithHeader("Sec-Fetch-Site", "cross-site"), "private-orders.42").AssertStatus(419)
}

func TestARegisteredChannelPatternMustBeValid(t *testing.T) {
	for _, pattern := range []string{"orders.{order", "orders.{}", "orders.{a}.{a}", "orders 42"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("the pattern %q was registered", pattern)
				}
			}()
			(&routing.Channels{}).Private(pattern, func(*web.Request) (bool, error) { return true, nil })
		}()
	}
}

type OrderShipped struct {
	OrderID int64  `json:"order_id"`
	Note    string `json:"-"`
}

func (e OrderShipped) BroadcastOn() []broadcast.Channel {
	return []broadcast.Channel{broadcast.Private("orders.42")}
}

func TestAFakeRecordsTheBroadcastsOfARequest(t *testing.T) {
	broadcasts := broadcasttest.New(t)
	client := laraveltest.New(t, laravel.Options{
		Broadcast: broadcasts,
		Routes: laravel.Routes{API: func(route *routing.Router, cfg *config.Config) {
			route.Post("/ship", func(r *web.Request) *web.Response {
				ctx := broadcast.ToOthers(r.Context())
				if err := r.Broadcast().Event(ctx, OrderShipped{OrderID: 42, Note: "fragile"}); err != nil {
					return web.Fail(err)
				}
				if err := r.Broadcast().Send(ctx, broadcast.Private("exports.1"), "export.progress", map[string]int{"percent": 75}); err != nil {
					return web.Fail(err)
				}

				return web.NoContent()
			})
		}},
	})

	client.WithHeader("X-Socket-ID", "111.222").PostJSON("/api/ship", nil).AssertNoContent()

	broadcasts.AssertBroadcastedTimes[OrderShipped](1).AssertBroadcastedWhere[OrderShipped](func(m broadcast.Message) bool {
		return m.Socket == "111.222" && m.Connection == "discard" && string(m.Data) == `{"order_id":42}`
	})
	progress := broadcasts.Named("export.progress")
	if len(progress) != 1 || progress[0].Event != nil || progress[0].Payload()["percent"] != 75.0 || progress[0].Channels[0] != broadcast.Private("exports.1") {
		t.Errorf("the export's progress was recorded as %+v", progress)
	}

	client.WithHeader("X-Socket-ID", "not-a-socket").PostJSON("/api/ship", nil).AssertStatus(http.StatusBadRequest)
}

func TestTheDefaultBroadcastConnectionMustWork(t *testing.T) {
	for name, change := range map[string]func(cfg *config.Config){
		"an unknown connection":   func(cfg *config.Config) { cfg.Broadcasting.Connection = "pusher" },
		"Reverb without a secret": func(cfg *config.Config) { cfg.Broadcasting.Connection = "reverb" },
		"a driver that isn't one": func(cfg *config.Config) {
			cfg.Broadcasting.Connections["ably"] = config.BroadcastConnection{Driver: "ably"}
		},
	} {
		cfg := laraveltest.Config()
		change(cfg)
		if _, err := laravel.New(laravel.Options{Config: cfg}); err == nil || !strings.Contains(err.Error(), "broadcast") {
			t.Errorf("an application with %s starts, or fails with %v", name, err)
		}
	}
}

func TestBroadcastingRefusesAnUnknownScheme(t *testing.T) {
	env := config.NewEnv(map[string]string{"REVERB_SCHEME": "ws"})
	config.FromEnv(env)
	if env.Err() == nil {
		t.Error("REVERB_SCHEME=ws is valid")
	}
}

// failing is a broadcast connection whose server is down.
type failing struct{}

var errReverbDown = errors.New("reverb is down")

func (failing) Publish(context.Context, broadcast.Message) error { return errReverbDown }

func TestADispatchedEventBroadcastsBeforeItsListenersRun(t *testing.T) {
	broadcasts := broadcasttest.New(t)
	var seen []int
	client := laraveltest.New(t, laravel.Options{
		Broadcast: broadcasts,
		Listeners: []laravel.Listener{
			laravel.Listen(func(_ context.Context, _ *laravel.App, e OrderShipped) error {
				seen = append(seen, len(broadcasts.Broadcasts()))
				return nil
			}),
		},
		Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Post("/ship", func(r *web.Request) *web.Response {
				if err := r.Events().Dispatch(broadcast.ToOthers(r.Context()), OrderShipped{OrderID: 42}); err != nil {
					return web.Fail(err)
				}
				return web.NoContent()
			})
		}},
	})

	client.WithHeader("X-Socket-ID", "111.222").PostJSON("/api/ship", nil).AssertNoContent()

	broadcasts.AssertBroadcastedWhere[OrderShipped](func(m broadcast.Message) bool { return m.Socket == "111.222" })
	if len(seen) != 1 || seen[0] != 1 {
		t.Errorf("the listener saw %v broadcasts, want it to run once, after the broadcast", seen)
	}
}

func TestAFailedBroadcastDoesntStopTheListeners(t *testing.T) {
	errWarehouse := errors.New("the warehouse is closed")
	ran := 0
	options := laravel.Options{
		Broadcast: failing{},
		Drivers:   []db.Driver{sqlite.Driver},
		Config:    laraveltest.Config(),
		Listeners: []laravel.Listener{
			laravel.Listen(func(_ context.Context, _ *laravel.App, e OrderShipped) error {
				ran++
				if e.Note == "fail" {
					return errWarehouse
				}
				return nil
			}),
		},
		Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Post("/ship", func(r *web.Request) *web.Response {
				err := r.Events().Dispatch(r.Context(), OrderShipped{OrderID: 42, Note: "fail"})
				txErr := r.DB().Transaction(r.Context(), func(tx *db.DB) error {
					return tx.Events().Dispatch(r.Context(), OrderShipped{OrderID: 42})
				})
				_, afterCommit := errors.AsType[*db.AfterCommitError](txErr)

				return web.JSON(map[string]bool{
					"broadcast":        errors.Is(err, errReverbDown),
					"listener":         errors.Is(err, errWarehouse),
					"after the commit": afterCommit && errors.Is(txErr, errReverbDown),
				})
			})
		}},
	}
	options.Config.Database.URL = "sqlite::memory:"
	client := laraveltest.New(t, options)

	client.PostJSON("/api/ship", nil).AssertOK().AssertJSON(map[string]bool{"broadcast": true, "listener": true, "after the commit": true})
	if ran != 2 {
		t.Errorf("the listener ran %d times, want once for each dispatch, despite the failed broadcasts", ran)
	}
}

func TestAnEventDispatchedInATransactionBroadcastsAtTheCommit(t *testing.T) {
	broadcasts := broadcasttest.New(t)
	var during []int
	options := laravel.Options{
		Broadcast: broadcasts,
		Drivers:   []db.Driver{sqlite.Driver},
		Config:    laraveltest.Config(),
		Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Post("/ship", func(r *web.Request) *web.Response {
				before := len(broadcasts.Broadcasts())
				err := r.DB().Transaction(r.Context(), func(tx *db.DB) error {
					if err := tx.Events().Dispatch(r.Context(), OrderShipped{OrderID: int64(r.Int("id"))}); err != nil {
						return err
					}
					during = append(during, len(broadcasts.Broadcasts())-before)
					if r.Bool("roll_back") {
						return errors.New("the warehouse is closed")
					}
					return nil
				})
				if err != nil {
					return web.Abort(http.StatusConflict)
				}
				return web.NoContent()
			})
		}},
	}
	options.Config.Database.URL = "sqlite::memory:"
	client := laraveltest.New(t, options)

	client.PostJSON("/api/ship", map[string]any{"id": 42}).AssertNoContent()
	client.PostJSON("/api/ship", map[string]any{"id": 7, "roll_back": true}).AssertStatus(http.StatusConflict)

	broadcasts.AssertBroadcastedTimes[OrderShipped](1).AssertBroadcastedWhere[OrderShipped](func(m broadcast.Message) bool {
		return string(m.Data) == `{"order_id":42}`
	})
	if len(during) != 2 || during[0] != 0 || during[1] != 0 {
		t.Errorf("inside the transactions, %v broadcasts had been published, want none", during)
	}
}

func TestAFakedEventDoesntBroadcast(t *testing.T) {
	broadcasts := broadcasttest.New(t)
	options := laravel.Options{
		Broadcast: broadcasts,
		Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Post("/ship", func(r *web.Request) *web.Response {
				return web.Fail(r.Events().Dispatch(r.Context(), OrderShipped{OrderID: 42}))
			})
		}},
	}
	events := eventtest.Fake(t, &options)
	client := laraveltest.New(t, options)

	client.PostJSON("/api/ship", nil)

	eventtest.AssertDispatched[OrderShipped](events)
	broadcasts.AssertNothingBroadcasted()
}
