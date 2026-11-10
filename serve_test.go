package laravel

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/internal/console"
)

func TestServeRefusesAKeyThatIsntValid(t *testing.T) {
	app := application(t, t.TempDir(), func(cfg *config.Config) { cfg.App.Key = "base64:dG9vIHNob3J0" })

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	var out bytes.Buffer
	err := app.serve(ctx, "127.0.0.1:0", console.New(&out, &out))

	if err == nil || !strings.Contains(err.Error(), "is 9 bytes, but AES-256-CBC needs 32") {
		t.Errorf("serve returned %v, want the key's problem", err)
	}
	if strings.Contains(out.String(), "Server running") {
		t.Errorf("serve started with a key that isn't valid:\n%s", out.String())
	}
}
