// Package head describes what goes in a page's <head>: its title,
// description, canonical link, robots rules, and the Open Graph and Twitter
// tags that link previews read. Crawlers read only the first HTML response,
// so Laravel renders these tags on the server, for views and Inertia pages
// alike.
//
// Each page's head comes from layers. The application's [Config] sets
// defaults, routes and route groups add their own, and handlers merge the
// metadata that depends on the request:
//
//	func Show(r *web.Request) *web.Response {
//		post, err := model.FromRoute[models.Post](r, "post")
//		if err != nil {
//			return web.Fail(err)
//		}
//
//		head.Merge(r, head.Head{Title: post.Title, Description: post.Excerpt})
//
//		return web.View(views.PostsShow(post))
//	}
//
// Layouts render the head with the head view function, as in {{head}},
// and Inertia's root view with the root's Head.
package head

import (
	"context"
	"maps"
	"slices"
	"sync"
)

// A Head is metadata for a page's <head>, for any layer: the defaults, a
// route, a handler, or an error page. A field left at its zero value leaves
// the lower layers' value in place.
type Head struct {
	// Title is the page's <title>. It renders through the title template,
	// as in "About · Laravel", except in the defaults, where it renders as
	// written and replaces the application's name on pages without a title.
	Title string
	// TitleTemplate is the template titles render through, where %s stands
	// for the title, such as "%s | Laravel News". It must hold %s once. The
	// highest layer's template wins, and the default is "%s · " and the
	// application's name. A template of "%s" renders the title as written.
	TitleTemplate string
	// Description is <meta name="description">. Open Graph and Twitter fall
	// back to it.
	Description string
	// Canonical is the page's canonical link, made by [CurrentURL] or
	// [CanonicalURL].
	Canonical *Canonical
	// Robots is <meta name="robots">, such as "noindex, nofollow".
	Robots string
	// Type is og:type, such as "website" or "article".
	Type string
	// SiteName is og:site_name.
	SiteName string
	// Images are the Open Graph images. A layer's images replace the lower
	// layers' images, and Twitter falls back to the first.
	Images []Image
	// TwitterCard is twitter:card, such as "summary" or
	// "summary_large_image". With a card, the Twitter tags fall back to the
	// Open Graph ones.
	TwitterCard string
	// Meta holds other <meta> tags by name, such as og:locale,
	// article:author, or twitter:site. Open Graph names render with
	// property, and other names with name. An entry replaces the tag a field
	// makes with the same name, as twitter:title replaces the title Twitter
	// falls back to.
	Meta map[string]string
	// Links are other <link> tags, such as the page in other languages or
	// the next page of a list. A higher layer's link with the same Rel and
	// Hreflang replaces a lower one's.
	Links []Link
	// Schemas are JSON-LD structured data, such as the jsonld package's
	// Product, which each render as a <script type="application/ld+json">.
	// A layer's schemas add to the lower layers', and a schema that encodes
	// the same as a lower one renders once.
	Schemas []Schema
}

// A Schema is JSON-LD structured data of a schema.org type. It encodes as
// a JSON object of the type's properties, and the head adds its @context
// and @type. The jsonld package has common types, and a struct of your
// own becomes one with a SchemaType method:
//
//	type JobPosting struct {
//		Title string `json:"title"`
//	}
//
//	func (JobPosting) SchemaType() string { return "JobPosting" }
//
// A schema with an empty @type, or with a null or empty value at any
// depth, fails the head's render with the path of the value, so leave
// empty fields out with omitzero.
type Schema interface {
	SchemaType() string
}

// An Image is an Open Graph image. A path, such as /images/hero.jpg,
// renders as a full URL, as crawlers need.
type Image struct {
	URL    string
	Alt    string
	Width  int
	Height int
}

// A Link is a <link> tag. A path in Href renders as a full URL.
type Link struct {
	// Rel is the link's relation, such as alternate, prev, or next.
	Rel string
	// Href is the URL it links to.
	Href string
	// Hreflang is the language of the page it links to, such as fr.
	Hreflang string
}

// A Canonical is a page's canonical link.
type Canonical struct {
	url  string
	keep []string
}

// CurrentURL returns a canonical link to the page's own URL, without its
// query string apart from the parameters named in keep, such as page for a
// list. So /posts?utm_source=news links to /posts.
func CurrentURL(keep ...string) *Canonical {
	return &Canonical{keep: keep}
}

// CanonicalURL returns a canonical link to a URL, or to a path in the
// application, such as /posts/1.
func CanonicalURL(url string) *Canonical {
	return &Canonical{url: url}
}

// Config is the application's head metadata, which every page starts from.
type Config struct {
	// Defaults is the head of every page.
	Defaults Head
	// Errors returns the head of an error page with the status, such as
	// robots rules that keep error pages out of search results. Its
	// metadata wins over the route's and the handler's. An error page's
	// title is the status's text, such as Not Found, and it has no canonical
	// link unless Errors gives it one.
	Errors func(status int) Head
}

type contextKey struct{}

// state is the head of one request: the application's metadata and what
// routes and handlers merged.
type state struct {
	config Config
	page   Page

	mu     sync.Mutex
	merged Head
	status int
}

// NewContext returns ctx with an empty head for one request to page, which
// starts from cfg. Laravel calls it for every request it handles.
func NewContext(ctx context.Context, cfg Config, page Page) context.Context {
	return context.WithValue(ctx, contextKey{}, &state{config: cfg, page: page})
}

func from(ctx context.Context, caller string) *state {
	st, ok := ctx.Value(contextKey{}).(*state)
	if !ok {
		panic("head." + caller + " needs the context of a request that Laravel handles: pass r, or the ctx that a handler or middleware passes on")
	}

	return st
}

// Merge adds metadata to the head of the page that ctx's request renders.
// In a handler, pass r. Later calls win, so a handler's metadata wins over
// a middleware's. Merge before the response renders: views and Inertia
// pages render when the handler returns. It panics when ctx isn't a
// request's that Laravel handles.
func Merge(ctx context.Context, h Head) {
	st := from(ctx, "Merge")
	st.mu.Lock()
	defer st.mu.Unlock()

	st.merged = overlay(st.merged, h)
}

// ErrorPage makes the page that ctx's request renders an error page with
// the status, which takes its title from the status and its metadata from
// the Config's Errors. Laravel calls it for error views and Inertia's error
// page, and a response of your own that shows an error may call it too.
func ErrorPage(ctx context.Context, status int) {
	st := from(ctx, "ErrorPage")
	st.mu.Lock()
	defer st.mu.Unlock()

	st.status = status
}

// overlay returns low with high's values over it.
func overlay(low, high Head) Head {
	merged := low
	for _, field := range []struct{ low, high *string }{
		{&merged.Title, &high.Title},
		{&merged.TitleTemplate, &high.TitleTemplate},
		{&merged.Description, &high.Description},
		{&merged.Robots, &high.Robots},
		{&merged.Type, &high.Type},
		{&merged.SiteName, &high.SiteName},
		{&merged.TwitterCard, &high.TwitterCard},
	} {
		if *field.high != "" {
			*field.low = *field.high
		}
	}
	if high.Canonical != nil {
		merged.Canonical = high.Canonical
	}
	if len(high.Images) > 0 {
		merged.Images = slices.Clone(high.Images)
	}

	if len(high.Meta) > 0 {
		merged.Meta = maps.Clone(low.Meta)
		if merged.Meta == nil {
			merged.Meta = map[string]string{}
		}
		maps.Copy(merged.Meta, high.Meta)
	}

	if len(high.Schemas) > 0 {
		merged.Schemas = append(slices.Clone(low.Schemas), high.Schemas...)
	}

	merged.Links = slices.Clone(low.Links)
	for _, link := range high.Links {
		at := slices.IndexFunc(merged.Links, func(l Link) bool { return l.Rel == link.Rel && l.Hreflang == link.Hreflang })
		if at >= 0 {
			merged.Links[at] = link
		} else {
			merged.Links = append(merged.Links, link)
		}
	}

	return merged
}
