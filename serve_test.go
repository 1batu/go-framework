package laravel

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/console"
)

func TestServeRefusesAKeyThatIsntValid(t *testing.T) {
	app := application(t, t.TempDir(), func(cfg *config.Config) { cfg.App.Key = "base64:dG9vIHNob3J0" })

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	var out bytes.Buffer
	err := app.serve(ctx, "127.0.0.1:0", console.New(nil, &out, &out))

	if err == nil || !strings.Contains(err.Error(), "is 9 bytes, but AES-256-CBC needs 32") {
		t.Errorf("serve returned %v, want the key's problem", err)
	}
	if strings.Contains(out.String(), "Server running") {
		t.Errorf("serve started with a key that isn't valid:\n%s", out.String())
	}
}

func TestLimitConnectionsCapsConcurrentOpenConnections(t *testing.T) {
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	limited := limitConnections(raw, 1)
	defer limited.Close()

	accepted := make(chan net.Conn, 2)
	go func() {
		for {
			c, err := limited.Accept()
			if err != nil {
				return
			}
			accepted <- c
		}
	}()

	firstClient, err := net.Dial("tcp", limited.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer firstClient.Close()

	firstServer := <-accepted

	secondClient, err := net.Dial("tcp", limited.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer secondClient.Close()

	select {
	case <-accepted:
		t.Fatal("accepted a second connection while the first was still open")
	case <-time.After(50 * time.Millisecond):
	}

	firstServer.Close()

	select {
	case secondServer := <-accepted:
		secondServer.Close()
	case <-time.After(time.Second):
		t.Fatal("second connection wasn't accepted after the first closed")
	}
}
