package reload_test

import (
	"strings"
	"testing"

	"github.com/laravel/go-framework/internal/reload"
)

func TestTheScriptCarriesTheNonceItIsGiven(t *testing.T) {
	dir := t.TempDir()

	if script := reload.Script(dir, "r4nd0m"); !strings.HasPrefix(script, `<script type="module" nonce="r4nd0m">`) {
		t.Errorf("the script starts %q, want the nonce attribute", script[:min(len(script), 60)])
	}
	if script := reload.Script(dir, ""); !strings.HasPrefix(script, `<script type="module">`) || strings.Contains(script, "nonce") {
		t.Errorf("the script starts %q, want no nonce attribute without a nonce", script[:min(len(script), 60)])
	}
}
