package laravel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laravel/go-framework/config"
)

func TestMakeFactoryPicksAFakeValueForEachKindOfColumn(t *testing.T) {
	dir := t.TempDir()
	app := migratingApp(t, dir, "", config.Local, nil)
	files := map[string]string{
		"go.mod": "module example.com/shop\n\ngo 1.27\n",
		"models/store.go": `package models

import "github.com/laravel/go-framework/numeric"

type Store struct {
	ID          int64
	Slug        string
	ULID        string
	IPAddress   string
	State       string
	PostalCode  string
	Zip         string
	Country     string
	CountryCode string
	Rating      float64
	Price       numeric.Decimal
}
`,
	}
	for name, contents := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if _, _, err := runCommand(t, app, "make:factory", "Store"); err != nil {
		t.Fatal(err)
	}
	source, err := os.ReadFile(filepath.Join(dir, "database", "factories", "store.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"Slug:        fake.Unique().Slug(),",
		"ULID:        fake.ULID(),",
		"IPAddress:   fake.IPv4(),",
		"State:       fake.State(),",
		"PostalCode:  fake.PostalCode(),",
		"Zip:         fake.PostalCode(),",
		"Country:     fake.Country(),",
		"CountryCode: fake.CountryCode(),",
		"Rating:      fake.Float(1, 100),",
		"Price:       fake.Decimal(1, 999, 2),",
	} {
		if !strings.Contains(string(source), line) {
			t.Errorf("make:factory wrote:\n%s\nwant the line %q", source, line)
		}
	}
}
