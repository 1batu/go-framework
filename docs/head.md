# Head metadata

- [Introduction](#introduction)
- [Rendering the head](#rendering-the-head)
    - [In views](#in-views)
    - [In Inertia pages](#in-inertia-pages)
- [Setting defaults](#setting-defaults)
    - [Titles](#titles)
    - [Error pages](#error-pages)
- [Metadata for routes](#metadata-for-routes)
- [Metadata for a page](#metadata-for-a-page)
    - [How layers combine](#how-layers-combine)
- [Open Graph and Twitter](#open-graph-and-twitter)
- [Other tags](#other-tags)
- [Testing the head](#testing-the-head)

<a name="introduction"></a>
## Introduction

When someone finds your blog post in a search result or shares it in a chat, the title, description, and image they see come from the page's `<head>`. Each page needs its own, and crawlers read only the first HTML response, so the tags must be there before any JavaScript runs. The `head` package builds these tags on the server, for [views](views.md) and [Inertia](inertia.md) pages alike.

You describe metadata with a `head.Head`. Your application sets defaults for every page, a route may add its own, and a handler adds the metadata that depends on the request. This handler gives each post's page the post's title, and tells social sites that the page is an article:

```go
package posts

import (
	"github.com/laravel/go-framework/head"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
	"app/resources/views"
)

func Show(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}

	head.Merge(r, head.Head{Title: post.Title, Type: "article"})

	return web.View(views.PostsShow(post))
}
```

<a name="rendering-the-head"></a>
## Rendering the head

The skeleton's Inertia root view already renders the head. If you write a layout for your own views, render the head there too.

<a name="in-views"></a>
### In views

Render `view.Head` in your layout's `<head>`, after tags that are the same on every page, such as `charset` and `viewport`. A layout that takes a title may pass it along, and it renders through the [title template](#titles):

```templ
// resources/views/layout.templ

package views

import (
	"github.com/laravel/go-framework/head"
	"github.com/laravel/go-framework/view"
)

templ Layout(title string) {
	<!DOCTYPE html>
	<html lang="en">
		<head>
			<meta charset="utf-8"/>
			<meta name="viewport" content="width=device-width, initial-scale=1"/>
			@view.Head(head.Head{Title: title})
			@view.Vite("resources/css/app.css")
		</head>
		<body>
			{ children... }
		</body>
	</html>
}
```

The head renders with the view, so call `head.Merge` before your handler returns. A `Head` given to `view.Head` wins over what your handler merged, so pass an empty title when the handler sets it.

<a name="in-inertia-pages"></a>
### In Inertia pages

The [root view](inertia.md#the-root-view) renders the head with `@page.Head`. Each page also carries its tags in a `head` prop, so Inertia's client can update them as the visitor navigates. The skeleton turns this on with the client's `serverHead` option, in `resources/js/app.tsx`:

```ts
createInertiaApp({
    serverHead: true,
    // ...
});
```

Leave out the client's `title` callback, because the server already renders your title through its [title template](#titles). Set the title, description, and social tags with `head.Merge`, and keep Inertia's `<Head>` component for tags the server doesn't render. A `<title>` in `<Head>` wins once the page hydrates, while crawlers still read the server's title, so the two can disagree.

Don't render React's own `<title>` element in a page component either. React moves it into the document's head, and the next visit replaces the head's tags from the `head` prop, so React then fails to remove a title that's gone, with `Cannot read properties of null (reading 'removeChild')` in the browser's console.

A [partial reload](inertia.md#lazy-deferred-and-other-props), such as `router.reload({ only: ['reviews'] })`, leaves the `head` prop out, so the page keeps its head while some of its props change. Laravel sends the head as the `head` prop, so a page or shared prop of the same name fails the request with a `500`. Rename yours.

<a name="setting-defaults"></a>
## Setting defaults

Without any configuration, a page's title ends with your application's name, such as `About · Laravel`. Most sites also want a description, a canonical link, and social tags on every page. To set defaults for every page, give the `Head` option in `bootstrap/app.go` a `head.Config`:

```go
package bootstrap

import (
	laravel "github.com/laravel/go-framework"
	"github.com/laravel/go-framework/head"

	"app/services"
)

func Options(s services.Services) laravel.Options {
	return laravel.Options{
		// ...
		Head: head.Config{
			Defaults: head.Head{
				Description: "Build something great.",
				Canonical:   head.CurrentURL(),
				Type:        "website",
				SiteName:    "Laravel",
				TwitterCard: "summary_large_image",
			},
		},
	}
}
```

`head.CurrentURL()` links to the current page's URL without its query string, so `/posts?utm_source=news` and `/posts` share one canonical URL. To keep some query parameters, such as the page number of a list, name them, as in `head.CurrentURL("page")`. To link elsewhere, use `head.CanonicalURL("/posts/1")`.

<a name="titles"></a>
### Titles

A page's title renders through the title template, where `%s` stands for the title. The template defaults to `%s · ` and your application's name, so a page titled `About` renders `About · Laravel`. A page without a title uses your application's name alone. A title in the defaults renders as written, without the template, and replaces the application's name on pages that set no title of their own.

To change the template, set `TitleTemplate` in the defaults, such as `"%s | Laravel News"`. A route group may set its own, such as `"%s · Admin"` for an admin area. A template of `"%s"` renders titles as written. A template must hold `%s` once, and a page whose template doesn't fails to render.

<a name="error-pages"></a>
### Error pages

Every error page gets its status's text as its title, such as `Not Found · Laravel`. Search engines shouldn't index error pages, and a missing page deserves a friendlier description. The config's `Errors` function returns the metadata for an error page with the status:

```go
Head: head.Config{
	Errors: func(status int) head.Head {
		if status == http.StatusNotFound {
			return head.Head{Robots: "noindex", Description: "The page you're looking for could not be found."}
		}

		return head.Head{Robots: "noindex"}
	},
},
```

Error metadata wins over route and handler metadata. It applies to your [error views](views.md#error-pages) and the [Inertia error page](inertia.md#error-pages). Error pages leave out the canonical link, unless the error metadata sets one.

<a name="metadata-for-routes"></a>
## Metadata for routes

Some pages have metadata you know ahead of time, such as a contact page's title, or a robots rule for a whole admin area. Routes and route groups take a `head.Head` with `WithHead`, in your route file:

```go
route.View("/contact", views.Contact()).WithHead(head.Head{Title: "Contact Us", Description: "Get in touch."})

admin := route.Prefix("/admin").WithHead(head.Head{Robots: "noindex, nofollow", TitleTemplate: "%s · Admin"})
admin.Get("/dashboard", dashboard.Show).WithHead(head.Head{Title: "Dashboard"})
```

Groups nest, and a route's metadata wins over its groups', as an inner group's wins over an outer group's.

<a name="metadata-for-a-page"></a>
## Metadata for a page

Most metadata depends on the request, such as the title of the post being viewed. `head.Merge` adds metadata to the current request's page. Call it in a handler or a middleware before the response renders. You may call it more than once, and later calls win. This handler gives a post its social image, and hides unpublished posts from search engines:

```go
package posts

import (
	"fmt"

	"github.com/laravel/go-framework/head"
	"github.com/laravel/go-framework/model"
	"github.com/laravel/go-framework/web"

	"app/models"
	"app/resources/views"
)

func Show(r *web.Request) *web.Response {
	post, err := model.FromRoute[models.Post](r, "post")
	if err != nil {
		return web.Fail(err)
	}

	head.Merge(r, head.Head{
		Title:  post.Title,
		Type:   "article",
		Images: []head.Image{{URL: fmt.Sprintf("/images/posts/%d.jpg", post.ID), Alt: post.Title, Width: 1200, Height: 630}},
	})

	if post.PublishedAt == nil {
		head.Merge(r, head.Head{Robots: "noindex, nofollow"})
	}

	return web.View(views.PostsShow(post))
}
```

When several handlers describe the same model, give the model a method that returns its `head.Head`, as in `head.Merge(r, post.Head())`.

<a name="how-layers-combine"></a>
### How layers combine

From lowest to highest, the layers are:

1. Your application's name as the title.
2. The defaults.
3. The route's groups, then the route.
4. Every `head.Merge` call, in order.
5. The `Head` that a layout gives `view.Head`.
6. On an error page, the status's text as the title, then the config's `Errors`.

Each field of a higher layer that isn't empty wins, and lower layers keep their other fields. A route's description survives a handler that sets only the title. A layer's `Images` replace the lower layers' images, so a post's hero image doesn't sit next to the site's default image. `Meta` entries and `Links` replace the lower layers' entries with the same name, or the same `Rel` and `Hreflang`, and add to the rest.

<a name="open-graph-and-twitter"></a>
## Open Graph and Twitter

When someone shares a link, the site that shows the preview reads the page's Open Graph and Twitter tags. With the [defaults above](#setting-defaults), the handler for `/posts/1` makes this call:

```go
head.Merge(r, head.Head{
	Title:       "Introducing head metadata",
	Description: "Titles and social tags for every page.",
	Images:      []head.Image{{URL: "/images/social.jpg", Alt: "Introducing head metadata"}},
})
```

The page's head then has these tags:

```html
<title>Introducing head metadata · Laravel</title>
<meta name="description" content="Titles and social tags for every page.">
<link rel="canonical" href="https://example.com/posts/1">
<meta property="og:type" content="website">
<meta property="og:site_name" content="Laravel">
<meta property="og:title" content="Introducing head metadata · Laravel">
<meta property="og:description" content="Titles and social tags for every page.">
<meta property="og:image" content="https://example.com/images/social.jpg">
<meta property="og:image:alt" content="Introducing head metadata">
<meta name="twitter:card" content="summary_large_image">
<meta name="twitter:title" content="Introducing head metadata · Laravel">
<meta name="twitter:description" content="Titles and social tags for every page.">
<meta name="twitter:image" content="https://example.com/images/social.jpg">
<meta name="twitter:image:alt" content="Introducing head metadata">
```

Once a head has an Open Graph field, `og:title` and `og:description` come from the page's title and description. Once it has a `TwitterCard`, the Twitter tags come from the Open Graph ones. So you rarely set a value twice. To give social sites different text, set it in `Meta`, as in `Meta: map[string]string{"og:title": "Read this first"}`, and the Twitter tags follow it.

A path, such as `/images/social.jpg`, becomes a full URL, because crawlers need one.

<a name="other-tags"></a>
## Other tags

For any other `<meta>` tag that changes from page to page, add it to `Meta` by name. Open Graph names, such as `og:locale` and `article:author`, render with `property`, and other names with `name`:

```go
head.Merge(r, head.Head{Meta: map[string]string{
	"article:author": post.Author,
	"twitter:site":   "@laravelphp",
}})
```

`Links` adds `<link>` tags, such as the page in other languages, or the previous and next pages of a list. Use `head.CurrentURL("page")` on a list, so each page is its own canonical URL:

```go
head.Merge(r, head.Head{
	Canonical: head.CurrentURL("page"),
	Links: []head.Link{
		{Rel: "alternate", Href: "/fr/posts", Hreflang: "fr"},
		{Rel: "next", Href: "/posts?page=3"},
	},
})
```

Tags that are the same on every page, such as your icons, theme color, and font preloads, belong in your layout or root view as plain HTML.

<a name="testing-the-head"></a>
## Testing the head

In your [HTTP tests](testing.md), these assertions read the `<head>` of an HTML response, or the `head` prop of an Inertia visit, so one test covers views and Inertia pages alike:

```go
package routes_test

import (
	"testing"

	"github.com/laravel/go-framework/laraveltest"

	"app/bootstrap"
	"app/services"
)

func TestPostPagesHaveSocialTags(t *testing.T) {
	client := laraveltest.New(t, bootstrap.Options(services.Services{}))

	client.Get("/posts/1").AssertOK().
		AssertTitle("Hello World · Laravel").
		AssertMeta("og:title", "Hello World · Laravel").
		AssertLink("canonical", "http://example.com/posts/1").
		AssertMetaMissing("robots")
}
```

| Assertion | What it checks |
| --- | --- |
| `AssertTitle(text)` | That the head has one `<title>`, with this text. |
| `AssertMeta(name, content)` | That the `<meta>` tag with this `name` or `property` has this content. |
| `AssertMetaMissing(name)` | That the head has no `<meta>` tag with this `name` or `property`. |
| `AssertLink(rel, href)` | That a `<link>` tag has this `rel` and URL. |
