package view

import (
	"context"
	"io"
	"strings"

	"github.com/a-h/templ"

	"github.com/laravel/go-framework/pagination"
)

// Links renders a paginator's numbered page links, with previous and next
// links at either end, styled with Tailwind:
//
//	for _, post := range posts.Items() {
//		@PostCard(post)
//	}
//	@view.Links(posts)
//
// It renders nothing when every item fits on one page. For other markup,
// loop over the paginator's Links method yourself.
//
// Tailwind generates only the classes it finds in the application's files,
// so the application's CSS names the classes that Links and SimpleLinks use:
//
//	@source inline("flex items-center justify-between gap-1 rounded-md border border-gray-200 border-gray-300 border-gray-900 bg-gray-900 hover:bg-gray-50 px-3 py-1.5 text-sm text-white text-gray-400 text-gray-700");
func Links(paginator interface{ Links() []pagination.Link }) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		links := paginator.Links()
		if len(links) <= 3 {
			return nil
		}

		var b strings.Builder
		b.WriteString(`<nav role="navigation" aria-label="Pagination" class="flex items-center gap-1">`)
		for i, link := range links {
			rel := ""
			switch i {
			case 0:
				rel = "prev"
			case len(links) - 1:
				rel = "next"
			}
			writeLink(&b, link, rel)
		}
		b.WriteString(`</nav>`)
		_, err := io.WriteString(w, b.String())

		return err
	})
}

// SimpleLinks renders a paginator's previous and next links, styled with
// Tailwind. It suits every paginator, including a simple or cursor
// paginator, which doesn't count its pages. It renders nothing when there's
// neither a previous nor a next page.
func SimpleLinks(paginator interface {
	PreviousPageURL() string
	NextPageURL() string
}) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		previous, next := paginator.PreviousPageURL(), paginator.NextPageURL()
		if previous == "" && next == "" {
			return nil
		}

		var b strings.Builder
		b.WriteString(`<nav role="navigation" aria-label="Pagination" class="flex items-center justify-between">`)
		writeLink(&b, pagination.Link{URL: previous, Label: "« Previous"}, "prev")
		writeLink(&b, pagination.Link{URL: next, Label: "Next »"}, "next")
		b.WriteString(`</nav>`)
		_, err := io.WriteString(w, b.String())

		return err
	})
}

const (
	linkClass     = "rounded-md border border-gray-300 px-3 py-1.5 text-sm text-gray-700 hover:bg-gray-50"
	currentClass  = "rounded-md border border-gray-900 bg-gray-900 px-3 py-1.5 text-sm text-white"
	disabledClass = "rounded-md border border-gray-200 px-3 py-1.5 text-sm text-gray-400"
)

// writeLink writes one page link: a link to another page, the current
// page, or a gap or an end with nowhere to go.
func writeLink(b *strings.Builder, link pagination.Link, rel string) {
	label := templ.EscapeString(link.Label)
	switch {
	case link.Active:
		b.WriteString(`<span aria-current="page" class="` + currentClass + `">` + label + `</span>`)
	case link.URL == "":
		b.WriteString(`<span aria-disabled="true" class="` + disabledClass + `">` + label + `</span>`)
	default:
		b.WriteString(`<a href="` + templ.EscapeString(link.URL) + `"`)
		if rel != "" {
			b.WriteString(` rel="` + rel + `"`)
		}
		b.WriteString(` class="` + linkClass + `">` + label + `</a>`)
	}
}
