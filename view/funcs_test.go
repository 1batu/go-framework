package view_test

import (
	"strings"
	"testing"
	"testing/fstest"
	"time"

	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/laraveltest"
	"github.com/laravel/go-framework/view"
)

type status string

type author struct {
	Name string
}

type order struct {
	Number int
	Status status
	Total  float64
	Author *author
	PaidAt *time.Time
}

func render(t *testing.T, debug bool, source string, data any) (string, error) {
	t.Helper()
	cfg := laraveltest.Config()
	cfg.App.Debug = debug
	client := laraveltest.New(t, laravel.Options{
		Config: cfg,
		Views:  fstest.MapFS{"page.html": {Data: []byte(source)}},
	})

	html, err := view.Render(client.Context(), "page", data)

	return string(html), err
}

func TestFormattingFunctions(t *testing.T) {
	createdAt := time.Date(2026, 10, 5, 2, 30, 0, 0, time.UTC)
	tests := []struct {
		name, source string
		data         any
		want         string
	}{
		{"upper of a named string", `{{upper .}}`, status("paid"), "PAID"},
		{"lower", `{{. | lower}}`, "PAID", "paid"},
		{"title", `{{title .}}`, "a nice title", "A Nice Title"},
		{"date in its default layout", `{{date .}}`, createdAt, "October 5, 2026"},
		{"date in a layout", `{{. | date "Jan 2, 15:04"}}`, createdAt, "Oct 5, 02:30"},
		{"date in a location", `{{date "Jan 2, 15:04" "America/Chicago" .}}`, createdAt, "Oct 4, 21:30"},
		{"date of a nil time", `[{{date .}}]`, (*time.Time)(nil), "[]"},
		{"date of a time's pointer", `{{date .}}`, &createdAt, "October 5, 2026"},
		{"forHumans", `{{forHumans .}}`, time.Now().Add(-3*time.Minute - time.Second), "3 minutes ago"},
		{"default replaces an empty string", `{{. | default "Untitled"}}`, "", "Untitled"},
		{"default replaces zero", `{{default "none" .}}`, 0, "none"},
		{"default keeps a value", `{{. | default "Untitled"}}`, "Hello", "Hello"},
		{"round to a whole number", `{{round .}}`, 2.5, "3"},
		{"round away from zero", `{{. | round 1}}`, -2.25, "-2.3"},
		{"round an integer", `{{round 2 .}}`, 7, "7"},
	}
	for _, test := range tests {
		got, err := render(t, false, test.source, test.data)
		if err != nil || got != test.want {
			t.Errorf("%s: %s rendered %q, %v, want %q", test.name, test.source, got, err, test.want)
		}
	}
}

func TestListFunctions(t *testing.T) {
	ada, grace := &author{"Ada"}, &author{"Grace"}
	paidAt := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	orders := []order{
		{Number: 1, Status: "paid", Total: 10.5, Author: grace, PaidAt: &paidAt},
		{Number: 2, Status: "open", Total: 4, Author: ada},
		{Number: 3, Status: "paid", Total: 1.25},
	}
	tests := []struct {
		name, source string
		data         any
		want         string
	}{
		{"join", `{{. | join ", "}}`, []int{1, 2, 3}, "1, 2, 3"},
		{"join a nil list", `[{{join ", " .}}]`, []string(nil), "[]"},
		{"first", `{{first .}}`, []string{"a", "b"}, "a"},
		{"last", `{{last .}}`, []string{"a", "b"}, "b"},
		{"first of an empty list", `{{with first .}}{{.}}{{else}}none{{end}}`, []string{}, "none"},
		{"sort numbers as numbers", `{{sort . | join " "}}`, []int{10, 9, 100}, "9 10 100"},
		{"sort by a field, nil first", `{{range sort "Author.Name" .}}{{.Number}}{{end}}`, orders, "321"},
		{"sort keeps equal items in order", `{{range sort "Status" .}}{{.Number}}{{end}}`, orders, "213"},
		{"sort keeps the list's type", `{{range sort "Total" .}}{{.Status}} {{end}}`, orders, "paid open paid "},
		{"reverse", `{{reverse . | join ""}}`, []string{"a", "b", "c"}, "cba"},
		{"unique", `{{unique . | join ""}}`, []string{"a", "b", "a", "c", "b"}, "abc"},
		{"pluck through a nil pointer", `{{pluck "Author.Name" . | join ","}}`, orders, "Grace,Ada,"},
		{"pluck from maps", `{{pluck "name" . | join ","}}`, []map[string]any{{"name": "a"}, {"name": "b"}}, "a,b"},
		{"groupBy in order of first appearance", `{{range groupBy "Status" .}}{{.Key}}:{{len .Items}} {{end}}`, orders, "paid:2 open:1 "},
		{"groupBy keeps the items", `{{range groupBy "Status" .}}{{range .Items}}{{.Number}}{{end}} {{end}}`, orders, "13 2 "},
		{"batch", `{{range batch 2 .}}[{{join "" .}}]{{end}}`, []string{"a", "b", "c", "d", "e"}, "[ab][cd][e]"},
		{"sum integers", `{{sum .}}`, []int{1, 2, 3}, "6"},
		{"sum a field of floats", `{{sum "Total" .}}`, orders, "15.75"},
		{"sum an empty list", `{{sum .}}`, []float64{}, "0"},
		{"min", `{{min .}}`, []int{3, -1, 2}, "-1"},
		{"max of a field", `{{max "Number" .}}`, orders, "3"},
		{"min skips nil", `{{min "PaidAt" . | date}}`, orders, "January 2, 2026"},
		{"max of an empty list", `{{with max .}}{{.}}{{else}}none{{end}}`, []int{}, "none"},
		{"seq to a last number", `{{seq 3 | join ","}}`, nil, "1,2,3"},
		{"seq from a first number", `{{seq 2 4 | join ","}}`, nil, "2,3,4"},
		{"seq with a step", `{{seq 10 -5 0 | join ","}}`, nil, "10,5,0"},
	}
	for _, test := range tests {
		got, err := render(t, false, test.source, test.data)
		if err != nil || got != test.want {
			t.Errorf("%s: %s rendered %q, %v, want %q", test.name, test.source, got, err, test.want)
		}
	}
}

func TestListFunctionsExplainMistakes(t *testing.T) {
	tests := []struct {
		name, source string
		data         any
		want         string
	}{
		{"sort of mixed values", `{{sort .}}`, []any{1, "a"}, "can't be compared"},
		{"a field that doesn't exist", `{{pluck "Nope" .}}`, []author{{"Ada"}}, "view_test.author has no exported field Nope"},
		{"a list that isn't one", `{{first .}}`, "text", "a list is needed, not string"},
		{"seq with no step", `{{seq 1 0 5}}`, nil, "seq's step can't be 0"},
		{"date of text", `{{date .}}`, "2026-10-05", "a time.Time is needed, not string"},
	}
	for _, test := range tests {
		_, err := render(t, false, test.source, test.data)
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %s failed with %v, want %q", test.name, test.source, err, test.want)
		}
	}
}

func TestDumpShowsOnlyInDebugMode(t *testing.T) {
	data := author{Name: `<b>Ada</b>`}

	got, err := render(t, true, `{{dump .}}`, data)
	if want := `<pre class="dump">view_test.author{Name:&#34;&lt;b&gt;Ada&lt;/b&gt;&#34;}</pre>`; err != nil || got != want {
		t.Errorf("in debug mode, dump rendered %q, %v, want %q", got, err, want)
	}

	got, err = render(t, false, `[{{dump .}}]`, data)
	if err != nil || got != "[]" {
		t.Errorf("outside debug mode, dump rendered %q, %v, want nothing", got, err)
	}
}

func TestExists(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{
		Views: fstest.MapFS{"plans/pro.html": {Data: []byte(`Pro`)}},
	})

	if !view.Exists(client.Context(), "plans.pro") {
		t.Error("plans.pro doesn't exist")
	}
	if view.Exists(client.Context(), "plans.free") {
		t.Error("plans.free exists")
	}
	if !view.Exists(client.Context(), "mail::button") {
		t.Error("mail's button doesn't exist")
	}
}
