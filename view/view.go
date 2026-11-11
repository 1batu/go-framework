// Package view renders the application's views: html/template files under
// resources/views, named with dots, so admin/profile.html is admin.profile.
//
// A view may use another by name. A page calls its layout and overrides the
// layout's blocks:
//
//	{{template "layouts.app" .}}
//
//	{{define "title"}}New post{{end}}
//
//	{{define "content"}}
//		<form method="POST">...</form>
//	{{end}}
//
// Each view is parsed with the views it uses, and the view itself last, so
// its definitions replace the defaults of its layout's blocks. Two pages
// that define the same block never meet.
//
// A package's views take its namespace and two colons, so inspire::quote is
// quote.html in the views the package registered as inspire. The
// application's own vendor/inspire/quote.html takes its place when it
// exists.
//
// Handlers render views with web.View. This package is the engine beneath.
package view

import (
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"path"
	"strings"
	"sync"
	"text/template/parse"
)

// ErrNotFound means no file holds the view.
var ErrNotFound = errors.New("view: not found")

// An Engine finds, parses, and renders views.
type Engine struct {
	// FS holds the views, such as os.DirFS("resources/views") or an
	// embed.FS.
	FS fs.FS
	// Namespaces holds packages' views by namespace, such as inspire for
	// the views named inspire::quote.
	Namespaces map[string]fs.FS
	// Funcs are the functions views may call. Every function a view uses
	// must be here when the view is parsed. Render may replace their
	// implementations for one render, but not add others.
	Funcs template.FuncMap
	// Reload reads each view again on every render, so an edit shows on
	// the next request. Without it, a view is parsed once.
	Reload bool

	cache sync.Map // view name to *template.Template
}

// Exists reports whether a view exists.
func (e *Engine) Exists(name string) bool {
	files, at := e.locate(name)
	if files == nil {
		return false
	}
	_, err := fs.Stat(files, at)

	return err == nil
}

// locate returns the files that hold a view and the view's path in them.
// A package's view is the application's copy in vendor/<namespace> when
// there is one. The files are nil when nothing can hold the view.
func (e *Engine) locate(name string) (fs.FS, string) {
	namespace, rest, ok := strings.Cut(name, "::")
	if !ok {
		return e.FS, file(name)
	}

	override := path.Join("vendor", namespace, file(rest))
	if e.FS != nil {
		if _, err := fs.Stat(e.FS, override); err == nil {
			return e.FS, override
		}
	}

	return e.Namespaces[namespace], file(rest)
}

// Render writes the view to w with data. A fragment names one of the view's
// {{define}} blocks to render on its own, and "" renders the whole view.
// funcs replace some of [Engine.Funcs] for this render, such as helpers
// bound to the current request.
func (e *Engine) Render(w io.Writer, name, fragment string, data any, funcs template.FuncMap) error {
	parsed, err := e.template(name)
	if err != nil {
		return err
	}

	// A parsed view is never run itself, so it can be cloned for each render.
	clone, err := parsed.Clone()
	if err != nil {
		return fmt.Errorf("view: %s: %w", name, err)
	}
	if len(funcs) > 0 {
		clone.Funcs(funcs)
	}

	if fragment == "" {
		fragment = name
	} else if clone.Lookup(fragment) == nil {
		return fmt.Errorf("view: %s has no fragment %q: define it with {{define %q}}", name, fragment, fragment)
	}

	return clone.ExecuteTemplate(w, fragment, data)
}

func (e *Engine) template(name string) (*template.Template, error) {
	if !e.Reload {
		if cached, ok := e.cache.Load(name); ok {
			return cached.(*template.Template), nil
		}
	}

	parsed, err := e.parse(name)
	if err != nil {
		return nil, err
	}
	if !e.Reload {
		e.cache.Store(name, parsed)
	}

	return parsed, nil
}

// parse returns the view with every view it uses, parsed so that a view
// comes after the views it uses.
func (e *Engine) parse(name string) (*template.Template, error) {
	sources := map[string]string{}
	var order []string

	var visit func(name string) error
	visit = func(name string) error {
		if _, seen := sources[name]; seen {
			return nil
		}

		files, at := e.locate(name)
		if files == nil {
			namespace, _, _ := strings.Cut(name, "::")
			return fmt.Errorf("%w: %s, since no package registered views under %s", ErrNotFound, name, namespace)
		}
		source, err := fs.ReadFile(files, at)
		if errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("%w: %s, which would be %s", ErrNotFound, name, at)
		}
		if err != nil {
			return fmt.Errorf("view: reading %s: %w", name, err)
		}
		sources[name] = string(source)

		alone, err := template.New(name).Funcs(e.Funcs).Parse(string(source))
		if err != nil {
			return fmt.Errorf("view: %w", err)
		}
		for _, used := range uses(alone) {
			if alone.Lookup(used) == nil && e.Exists(used) {
				if err := visit(used); err != nil {
					return err
				}
			}
		}
		order = append(order, name)

		return nil
	}
	if err := visit(name); err != nil {
		return nil, err
	}

	// The first view is the set's root. A root of its own name, made with
	// New and left empty, would shadow it once the set is cloned.
	set, err := template.New(order[0]).Funcs(e.Funcs).Parse(sources[order[0]])
	if err != nil {
		return nil, fmt.Errorf("view: %w", err)
	}
	for _, each := range order[1:] {
		if _, err := set.New(each).Parse(sources[each]); err != nil {
			return nil, fmt.Errorf("view: %w", err)
		}
	}

	return set, nil
}

// file returns the path of a view's file, so admin.profile is
// admin/profile.html.
func file(name string) string {
	return path.Join(strings.Split(name, ".")...) + ".html"
}

// uses returns the names of the templates t calls with {{template}}.
func uses(t *template.Template) []string {
	var names []string
	var walk func(node parse.Node)
	walk = func(node parse.Node) {
		switch node := node.(type) {
		case *parse.ListNode:
			if node != nil {
				for _, child := range node.Nodes {
					walk(child)
				}
			}
		case *parse.TemplateNode:
			names = append(names, node.Name)
		case *parse.IfNode:
			walk(node.List)
			walk(node.ElseList)
		case *parse.RangeNode:
			walk(node.List)
			walk(node.ElseList)
		case *parse.WithNode:
			walk(node.List)
			walk(node.ElseList)
		}
	}
	for _, each := range t.Templates() {
		if each.Tree != nil {
			walk(each.Tree.Root)
		}
	}

	return names
}
