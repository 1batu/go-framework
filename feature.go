package laravel

import (
	"context"
	"flag"
	"fmt"
	"slices"
	"strings"

	"github.com/laravel/go-framework/console"
	"github.com/laravel/go-framework/feature"
)

type featurePurgeCommand struct {
	except        []string
	exceptDefined bool
}

func (*featurePurgeCommand) Name() string        { return "feature:purge" }
func (*featurePurgeCommand) Description() string { return "Purge features from storage" }

func (*featurePurgeCommand) Arguments() []Argument {
	return []Argument{{Name: "FEATURES", Description: "The features to purge; omit them to purge every stored feature", Many: true}}
}

func (p *featurePurgeCommand) Flags(flags *flag.FlagSet) {
	flags.Func("except", "Keep this `feature`; pass it once for each", func(name string) error {
		p.except = append(p.except, name)

		return nil
	})
	flags.BoolVar(&p.exceptDefined, "except-defined", false, "Keep every feature the application still defines")
}

func (p *featurePurgeCommand) Run(ctx context.Context, app *App, c *console.Console) error {
	features := app.Features()
	stored, err := features.Store().Names(ctx)
	if err != nil {
		return err
	}
	slices.Sort(stored)
	stored = slices.Compact(stored)

	names := stored
	if len(c.Args) > 0 {
		names = nil
		for _, name := range slices.Compact(slices.Sorted(slices.Values(c.Args))) {
			if _, defined := features.Find(name); defined || slices.Contains(stored, name) {
				names = append(names, name)
				continue
			}
			if similar := similarFeature(features, name); similar != "" {
				c.Warn(fmt.Sprintf("Feature `%s` isn't defined or stored. Did you mean `%s`?", name, similar))
			} else {
				c.Warn(fmt.Sprintf("Feature `%s` isn't defined or stored.", name))
			}
		}
	}
	names = slices.DeleteFunc(names, func(name string) bool {
		_, defined := features.Find(name)

		return slices.Contains(p.except, name) || p.exceptDefined && defined
	})

	if len(names) == 0 {
		c.Info("No features to purge.")

		return nil
	}
	if err := features.Store().Purge(ctx, names...); err != nil {
		return err
	}

	if _, ok := features.Store().(*feature.MemoryStore); ok {
		c.Warn("The `memory` feature store only reaches this process, so other processes keep their values.")
	}
	if len(names) == 1 {
		c.Success(fmt.Sprintf("Feature `%s` purged.", names[0]))
	} else {
		c.Success(fmt.Sprintf("%d features purged.", len(names)))
	}

	return nil
}

// similarFeature returns the defined feature whose name differs from name
// only in its hyphens and underscores, such as new-api for new_api.
func similarFeature(features *feature.Features, name string) string {
	unify := func(name string) string { return strings.ReplaceAll(name, "-", "_") }
	for _, flag := range features.Defined() {
		if flag.Name() != name && unify(flag.Name()) == unify(name) {
			return flag.Name()
		}
	}

	return ""
}
