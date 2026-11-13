package laravel_test

import (
	"context"
	"fmt"
	"testing"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/crypt"
	"github.com/laravel/go-framework/db"
	"github.com/laravel/go-framework/db/sqlite"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/routing"
	"github.com/laravel/go-framework/web"
)

func TestHandlersEncryptColumnsWithTheApplicationsKey(t *testing.T) {
	type Vault struct {
		ID    int64                   `json:"id"`
		Token crypt.Encrypted[string] `json:"token"`
	}
	options := laravel.Options{
		Routes: laravel.Routes{API: func(route *routing.Router, _ *config.Config) {
			route.Put("/vaults/{vault}", func(r *web.Request) *web.Response {
				vault, err := model.FromRoute[Vault](r, "vault")
				if err != nil {
					return web.Fail(err)
				}
				var body struct {
					Token string `json:"token"`
				}
				if err := r.Bind(&body); err != nil {
					return web.Fail(err)
				}
				if err := model.Update(r.Context(), r.DB(), &vault, db.Values{"token": body.Token}); err != nil {
					return web.Fail(err)
				}

				return web.JSON(map[string]string{"token": vault.Token.Value})
			})
			route.Get("/vaults/{vault}", func(r *web.Request) *web.Response {
				vault, err := model.FromRoute[Vault](r, "vault")
				if err != nil {
					return web.Fail(err)
				}

				return web.JSON(vault)
			})
		}},
		Drivers: []db.Driver{sqlite.Driver},
		Config:  laraveltest.Config(),
		Migrations: []db.Migration{{Name: "2026_11_13_000000_create_vaults_table", Run: func(ctx context.Context, tx *db.DB) error {
			return tx.Schema().Create(ctx, "vaults", func(table *db.Blueprint) {
				table.ID()
				table.Text("token")
			})
		}}},
	}
	options.Config.Database.URL = "sqlite::memory:"
	client := laraveltest.New(t, options, laraveltest.RefreshDatabase)
	vault := Vault{Token: crypt.Encrypted[string]{Value: "ghp_old"}}
	if err := model.Create(t.Context(), client.DB(), &vault); err != nil {
		t.Fatal(err)
	}

	client.PutJSON(fmt.Sprintf("/api/vaults/%d", vault.ID), map[string]string{"token": "ghp_new"}).AssertOK().AssertJSON(map[string]string{"token": "ghp_new"})

	encrypter, err := client.App().Encrypter()
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := client.DB().SelectOne(t.Context(), &stored, "select token from vaults where id = ?", vault.ID); err != nil {
		t.Fatal(err)
	}
	if token, err := encrypter.DecryptString(stored); err != nil || token != "ghp_new" {
		t.Errorf("the application's key decrypts the column to %q, %v", token, err)
	}

	client.Get(fmt.Sprintf("/api/vaults/%d", vault.ID)).AssertStatus(500).AssertDontSee("ghp_new")
}
