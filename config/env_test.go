package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/laravel/go-framework/config"
)

func TestRootIsTheDirectoryOfTheNearestGoMod(t *testing.T) {
	app := t.TempDir()
	if err := os.WriteFile(filepath.Join(app, "go.mod"), []byte("module app\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	handlers := filepath.Join(app, "handlers", "billing")
	if err := os.MkdirAll(handlers, 0o700); err != nil {
		t.Fatal(err)
	}

	t.Chdir(handlers)
	if got := config.Root(); got != app {
		t.Errorf("Root() in a subdirectory = %q, want %q", got, app)
	}

	server := t.TempDir()
	t.Chdir(server)
	if got := config.Root(); got != server {
		t.Errorf("Root() without a go.mod = %q, want the working directory %q", got, server)
	}
}
