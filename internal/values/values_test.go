package values

import (
	"context"
	"log/slog"
	"testing"
)

func TestValuesSurviveTheirJSON(t *testing.T) {
	type plan struct {
		Name  string `json:"name"`
		Seats int    `json:"seats"`
	}
	ctx := WithLogged(context.Background(),
		slog.String("tenant", "acme"),
		slog.Int("user", 7),
		slog.Float64("ratio", 0.5),
		slog.Group("team", slog.String("slug", "core")),
	)
	ctx = WithHidden(ctx, "plan", plan{"pro", 5})
	ctx = WithEntry(ctx, slog.String("command", "posts:prune"))

	logged, hidden, err := Encode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"tenant":"acme","user":7,"ratio":0.5,"team":{"slug":"core"}}`; string(logged) != want {
		t.Errorf("Encode returned %s, want %s", logged, want)
	}

	restored, err := Restore(WithLogged(context.Background(), slog.String("stale", "x")), logged, hidden)
	if err != nil {
		t.Fatal(err)
	}
	got := slog.GroupValue(Logged(restored)...).String()
	if want := "[tenant=acme user=7 ratio=0.5 team=[slug=core]]"; got != want {
		t.Errorf("the restored values are %s, want %s", got, want)
	}
	if Logged(restored)[1].Value.Kind() != slog.KindInt64 {
		t.Errorf("the whole number came back as %s", Logged(restored)[1].Value.Kind())
	}
	if p, ok := Hidden[plan](restored, "plan"); !ok || p != (plan{"pro", 5}) {
		t.Errorf("the hidden value came back as %+v, %t", p, ok)
	}
	if len(Entry(restored)) != 0 {
		t.Error("the entry attributes crossed into the restored context")
	}

	again, hiddenAgain, err := Encode(restored)
	if err != nil || string(again) != string(logged) || string(hiddenAgain) != string(hidden) {
		t.Errorf("encoding the restored values returned %s, %s, %v", again, hiddenAgain, err)
	}
}

func TestAValueThatIsntJSONNamesItsKey(t *testing.T) {
	ctx := WithLogged(context.Background(), slog.Any("callback", func() {}))
	if _, _, err := Encode(ctx); err == nil || err.Error()[:30] != "the context value `callback` c" {
		t.Errorf("Encode returned %v", err)
	}
}
