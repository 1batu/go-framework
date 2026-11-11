// Package pagination splits a list into pages, with the links that move
// between them.
//
// A query's Paginate, SimplePaginate, or CursorPaginate reads the page
// that a [Page] asks for, and returns a [Paginator], [SimplePaginator], or
// [CursorPaginator]. In a handler, r.Page(15) reads the page from the
// request's query string:
//
//	posts, err := model.Query[models.Post](r.DB()).Latest("id").Paginate(r.Context(), r.Page(15))
//	if err != nil {
//		return web.Fail(err)
//	}
//
//	return web.JSON(posts)
//
// A paginator encodes as JSON in Laravel's shape, with its items under
// data, beside its page numbers and links, so an Inertia page or an API
// client reads it as it reads Laravel's.
package pagination

import (
	"cmp"
	"encoding/json/v2"
	"maps"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// A Page is the page of a list to read: its number or cursor, how many
// items a page holds, and the URL that links to other pages start from. In
// a handler, r.Page(15) reads it from the request. A command or a test
// builds one:
//
//	page := pagination.Page{Number: 2, Size: 15}
type Page struct {
	// Number is the page to read, starting at 1. Less than 1 reads page 1,
	// and pages stop at 4,294,967,295.
	Number int
	// Size is how many items a page holds. Less than 1 holds 1.
	Size int
	// Cursor is where a cursor page starts. The zero Cursor reads the first
	// page. Paginate and SimplePaginate ignore it.
	Cursor Cursor
	// Name is the query parameter that holds the page in page URLs. Empty
	// is page, or cursor for a cursor page.
	Name string
	// URL is the URL that page URLs start from. Its query parameters are
	// the ones WithQueryString keeps. Nil starts page URLs from /.
	URL *url.URL
}

// maxPage is the last page a paginator reads. It keeps every page's offset
// within what a database takes, for any page size under two billion.
const maxPage = math.MaxUint32

// number returns the page number, from 1 to maxPage.
func (p Page) number() int {
	return min(max(p.Number, 1), maxPage)
}

// size returns the page size, at least 1.
func (p Page) size() int {
	return max(p.Size, 1)
}

// Offset returns how many items come before the page, for a query you
// write yourself:
//
//	err := conn.Select(ctx, &rows, "select * from subscribers order by id limit ? offset ?", page.Size, page.Offset())
func (p Page) Offset() int {
	before, size := p.number()-1, p.size()
	if before > math.MaxInt/size {
		return math.MaxInt
	}

	return before * size
}

// links builds the URLs of a paginator's pages: its query parameter, set
// to a page number or a cursor, added to path.
type links struct {
	name string
	path string
	// query holds the parameters page URLs carry beside the page.
	query url.Values
	// request holds the request's parameters, for WithQueryString.
	request url.Values
}

func newLinks(page Page, name string) links {
	l := links{name: name, path: "/", query: url.Values{}}
	if page.URL != nil {
		path := *page.URL
		path.RawQuery, path.ForceQuery, path.Fragment, path.RawFragment = "", false, "", ""
		l.path = path.String()
		l.request = page.URL.Query()
	}

	return l
}

// url returns the URL of the page whose parameter's value is value.
func (l links) url(value string) string {
	separator := "?"
	if strings.Contains(l.path, "?") {
		separator = "&"
	}
	query := url.QueryEscape(l.name) + "=" + url.QueryEscape(value)
	if len(l.query) > 0 {
		query = l.query.Encode() + "&" + query
	}

	return l.path + separator + query
}

// with returns l with values added to its query, each key replacing the
// values that an earlier call set for it. The page's own parameter is left
// out, and so are empty values, such as a filter that r.Query read as "" when
// the request didn't send it.
func (l links) with(values url.Values) links {
	l.query = maps.Clone(l.query)
	for key, value := range values {
		if key == l.name {
			continue
		}
		value = slices.DeleteFunc(slices.Clone(value), func(v string) bool { return v == "" })
		if len(value) == 0 {
			delete(l.query, key)
		} else {
			l.query[key] = value
		}
	}

	return l
}

// pages are the page numbers of a paginator.
type pages struct {
	current int
	size    int
	links   links
}

func newPages(page Page) pages {
	return pages{current: page.number(), size: page.size(), links: newLinks(page, cmp.Or(page.Name, "page"))}
}

func (p pages) url(page int) string {
	return p.links.url(strconv.Itoa(max(page, 1)))
}

// rangeOf returns the 1-based positions of the first and last items of a
// page with count items, or nil for an empty page.
func (p pages) rangeOf(count int) (from, to *int) {
	if count == 0 {
		return nil, nil
	}
	first := (p.current-1)*p.size + 1
	last := first + count - 1

	return &first, &last
}

// previousURL returns the previous page's URL, or nil on the first page.
func (p pages) previousURL() *string {
	if p.current <= 1 {
		return nil
	}
	link := p.url(p.current - 1)

	return &link
}

// A Paginator is a page of items, with the number of items across every
// page and a link to each page. A query's Paginate counts the matching
// rows, then reads one page of them.
//
// It encodes as JSON with the items under data, and with current_page,
// last_page, per_page, total, from, to, path, first_page_url,
// last_page_url, prev_page_url, next_page_url, and links. from and to are
// the positions of the page's first and last items, or null on an empty
// page.
type Paginator[T any] struct {
	items      []T
	total      int
	pages      pages
	onEachSide int
}

// New returns the page of items that page asks for, out of total items,
// for items you read yourself, such as with raw SQL:
//
//	page := r.Page(15)
//	var subscribers []Subscriber
//	err := conn.Select(ctx, &subscribers, "select id, email from subscribers order by id limit ? offset ?", page.Size, page.Offset())
//	// ...
//	return web.JSON(pagination.New(subscribers, total, page))
func New[T any](items []T, total int, page Page) *Paginator[T] {
	return &Paginator[T]{items: items, total: max(total, 0), pages: newPages(page), onEachSide: 3}
}

// Items returns the items on the page.
func (p *Paginator[T]) Items() []T {
	return p.items
}

// Map returns the paginator with each item replaced by what fn returns,
// such as a response struct for a model:
//
//	summaries := posts.Map(func(post models.Post) PostSummary {
//		return PostSummary{ID: post.ID, Title: post.Title}
//	})
func (p *Paginator[T]) Map[U any](fn func(T) U) *Paginator[U] {
	return &Paginator[U]{items: mapItems(p.items, fn), total: p.total, pages: p.pages, onEachSide: p.onEachSide}
}

func mapItems[T, U any](items []T, fn func(T) U) []U {
	mapped := make([]U, len(items))
	for i, item := range items {
		mapped[i] = fn(item)
	}

	return mapped
}

// CurrentPage returns the page's number, starting at 1.
func (p *Paginator[T]) CurrentPage() int {
	return p.pages.current
}

// LastPage returns the number of the last page. With no items, it's 1.
func (p *Paginator[T]) LastPage() int {
	return max((p.total+p.pages.size-1)/p.pages.size, 1)
}

// PerPage returns how many items a page holds.
func (p *Paginator[T]) PerPage() int {
	return p.pages.size
}

// Total returns the number of items across every page.
func (p *Paginator[T]) Total() int {
	return p.total
}

// HasMorePages reports whether a page follows this one.
func (p *Paginator[T]) HasMorePages() bool {
	return p.CurrentPage() < p.LastPage()
}

// URL returns the URL of a page.
func (p *Paginator[T]) URL(page int) string {
	return p.pages.url(page)
}

// PreviousPageURL returns the previous page's URL, or "" on the first page.
func (p *Paginator[T]) PreviousPageURL() string {
	return deref(p.pages.previousURL())
}

// NextPageURL returns the next page's URL, or "" on the last page.
func (p *Paginator[T]) NextPageURL() string {
	return deref(p.nextURL())
}

func (p *Paginator[T]) nextURL() *string {
	if !p.HasMorePages() {
		return nil
	}
	link := p.URL(p.CurrentPage() + 1)

	return &link
}

func deref(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}

// WithQueryString returns the paginator with the request's query
// parameters, such as a search and a sort order, kept in page URLs.
func (p *Paginator[T]) WithQueryString() *Paginator[T] {
	c := *p
	c.pages.links = p.pages.links.with(p.pages.links.request)

	return &c
}

// Appends returns the paginator with values added to page URLs, such as
// the filters a handler read. Each key replaces the values an earlier call
// set for it.
func (p *Paginator[T]) Appends(values url.Values) *Paginator[T] {
	c := *p
	c.pages.links = p.pages.links.with(values)

	return &c
}

// WithPath returns the paginator with page URLs built from path, such as
// /admin/users, instead of the request's URL.
func (p *Paginator[T]) WithPath(path string) *Paginator[T] {
	c := *p
	c.pages.links.path = path

	return &c
}

// OnEachSide returns the paginator with count page links on each side of
// the current page in [Paginator.Links]. The default is 3.
func (p *Paginator[T]) OnEachSide(count int) *Paginator[T] {
	c := *p
	c.onEachSide = max(count, 0)

	return &c
}

// A Link is an entry of a paginator's links: the previous page, a page
// number, a gap for the pages left out, or the next page.
type Link struct {
	// URL is the page's URL, or "" for a gap and for the previous or next
	// page past either end.
	URL string
	// Label is the text to show: a page number, ..., "« Previous", or
	// "Next »". As JSON, the previous and next labels hold the HTML
	// entities &laquo; and &raquo;, as Laravel's do.
	Label string
	// Page is the page's number, or 0 when URL is "".
	Page int
	// Active reports whether the link is to the current page.
	Active bool

	gap bool
}

// Links returns the links to render: the previous page, the pages around
// the current page with the first and last two pages, and the next page.
// A ... link stands for the pages left out.
func (p *Paginator[T]) Links() []Link {
	current := p.CurrentPage()
	previous := Link{URL: p.PreviousPageURL(), Label: "« Previous"}
	if current > 1 {
		previous.Page = current - 1
	}
	next := Link{URL: p.NextPageURL(), Label: "Next »"}
	if p.HasMorePages() {
		next.Page = current + 1
	}

	links := []Link{previous}
	for i, window := range p.windows() {
		if i > 0 {
			links = append(links, Link{Label: "...", gap: true})
		}
		for page := window[0]; page <= window[1]; page++ {
			links = append(links, Link{URL: p.URL(page), Label: strconv.Itoa(page), Page: page, Active: page == current})
		}
	}

	return append(links, next)
}

// windows returns the runs of page numbers, from and to, that Links shows,
// as Laravel's URL window does.
func (p *Paginator[T]) windows() [][2]int {
	current, last, side := p.CurrentPage(), p.LastPage(), p.onEachSide
	if last < side*2+8 {
		return [][2]int{{1, last}}
	}

	window := side + 4
	switch {
	case current <= window:
		return [][2]int{{1, window + side}, {last - 1, last}}
	case current > last-window:
		return [][2]int{{1, 2}, {last + 1 - (window + side), last}}
	}

	return [][2]int{{1, 2}, {current - side, current + side}, {last - 1, last}}
}

// pageLink and gapLink are a link as Laravel encodes it. A gap has no page.
type pageLink struct {
	URL    *string `json:"url"`
	Label  string  `json:"label"`
	Page   *int    `json:"page"`
	Active bool    `json:"active"`
}

type gapLink struct {
	URL    *string `json:"url"`
	Label  string  `json:"label"`
	Active bool    `json:"active"`
}

// entities writes the previous and next labels as Laravel encodes them.
var entities = strings.NewReplacer("«", "&laquo;", "»", "&raquo;")

func (l Link) encoded() any {
	if l.gap {
		return gapLink{Label: l.Label}
	}

	encoded := pageLink{Label: entities.Replace(l.Label), Active: l.Active}
	if l.URL != "" {
		encoded.URL, encoded.Page = &l.URL, &l.Page
	}

	return encoded
}

// MarshalJSON encodes the paginator in Laravel's shape.
func (p *Paginator[T]) MarshalJSON() ([]byte, error) {
	links := p.Links()
	encodedLinks := make([]any, len(links))
	for i, link := range links {
		encodedLinks[i] = link.encoded()
	}
	from, to := p.pages.rangeOf(len(p.items))

	return json.Marshal(struct {
		CurrentPage  int     `json:"current_page"`
		Data         []T     `json:"data"`
		FirstPageURL string  `json:"first_page_url"`
		From         *int    `json:"from"`
		LastPage     int     `json:"last_page"`
		LastPageURL  string  `json:"last_page_url"`
		Links        []any   `json:"links"`
		NextPageURL  *string `json:"next_page_url"`
		Path         string  `json:"path"`
		PerPage      int     `json:"per_page"`
		PrevPageURL  *string `json:"prev_page_url"`
		To           *int    `json:"to"`
		Total        int     `json:"total"`
	}{
		CurrentPage:  p.CurrentPage(),
		Data:         nonNil(p.items),
		FirstPageURL: p.URL(1),
		From:         from,
		LastPage:     p.LastPage(),
		LastPageURL:  p.URL(p.LastPage()),
		Links:        encodedLinks,
		NextPageURL:  p.nextURL(),
		Path:         p.pages.links.path,
		PerPage:      p.PerPage(),
		PrevPageURL:  p.pages.previousURL(),
		To:           to,
		Total:        p.total,
	})
}

// nonNil returns items, or an empty slice for nil, so data encodes as []
// with encoding/json too.
func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}

	return items
}

// ScrollMetadata returns the paginator's place among its pages for
// Inertia's infinite scroll. Past the last page, the previous page is the
// last page, so the client doesn't load every empty page between.
func (p *Paginator[T]) ScrollMetadata() ScrollMetadata {
	current := p.CurrentPage()
	metadata := ScrollMetadata{PageName: p.pages.links.name, CurrentPage: current}
	if current > 1 {
		metadata.PreviousPage = min(current-1, p.LastPage())
	}
	if p.HasMorePages() {
		metadata.NextPage = current + 1
	}

	return metadata
}

// A SimplePaginator is a page of items that knows only whether another
// page follows. A query's SimplePaginate reads one row more than the page
// holds instead of counting every row, which suits large tables and
// "load more" lists.
//
// It encodes as JSON like a [Paginator], without last_page,
// last_page_url, links, and total, and with current_page_url.
type SimplePaginator[T any] struct {
	items   []T
	hasMore bool
	pages   pages
}

// NewSimple returns the page of items that page asks for. When another
// page follows, items holds at least one item more than the page does, as
// a query that reads page.Size+1 rows returns, and the paginator keeps
// only the page's items.
func NewSimple[T any](items []T, page Page) *SimplePaginator[T] {
	pages := newPages(page)
	hasMore := len(items) > pages.size
	if hasMore {
		items = items[:pages.size]
	}

	return &SimplePaginator[T]{items: items, hasMore: hasMore, pages: pages}
}

// Items returns the items on the page.
func (p *SimplePaginator[T]) Items() []T {
	return p.items
}

// Map returns the paginator with each item replaced by what fn returns.
func (p *SimplePaginator[T]) Map[U any](fn func(T) U) *SimplePaginator[U] {
	return &SimplePaginator[U]{items: mapItems(p.items, fn), hasMore: p.hasMore, pages: p.pages}
}

// CurrentPage returns the page's number, starting at 1.
func (p *SimplePaginator[T]) CurrentPage() int {
	return p.pages.current
}

// PerPage returns how many items a page holds.
func (p *SimplePaginator[T]) PerPage() int {
	return p.pages.size
}

// HasMorePages reports whether a page follows this one.
func (p *SimplePaginator[T]) HasMorePages() bool {
	return p.hasMore
}

// URL returns the URL of a page.
func (p *SimplePaginator[T]) URL(page int) string {
	return p.pages.url(page)
}

// PreviousPageURL returns the previous page's URL, or "" on the first page.
func (p *SimplePaginator[T]) PreviousPageURL() string {
	return deref(p.pages.previousURL())
}

// NextPageURL returns the next page's URL, or "" on the last page.
func (p *SimplePaginator[T]) NextPageURL() string {
	return deref(p.nextURL())
}

func (p *SimplePaginator[T]) nextURL() *string {
	if !p.hasMore {
		return nil
	}
	link := p.URL(p.CurrentPage() + 1)

	return &link
}

// WithQueryString returns the paginator with the request's query
// parameters kept in page URLs.
func (p *SimplePaginator[T]) WithQueryString() *SimplePaginator[T] {
	c := *p
	c.pages.links = p.pages.links.with(p.pages.links.request)

	return &c
}

// Appends returns the paginator with values added to page URLs.
func (p *SimplePaginator[T]) Appends(values url.Values) *SimplePaginator[T] {
	c := *p
	c.pages.links = p.pages.links.with(values)

	return &c
}

// WithPath returns the paginator with page URLs built from path instead
// of the request's URL.
func (p *SimplePaginator[T]) WithPath(path string) *SimplePaginator[T] {
	c := *p
	c.pages.links.path = path

	return &c
}

// MarshalJSON encodes the paginator in Laravel's shape.
func (p *SimplePaginator[T]) MarshalJSON() ([]byte, error) {
	from, to := p.pages.rangeOf(len(p.items))

	return json.Marshal(struct {
		CurrentPage    int     `json:"current_page"`
		CurrentPageURL string  `json:"current_page_url"`
		Data           []T     `json:"data"`
		FirstPageURL   string  `json:"first_page_url"`
		From           *int    `json:"from"`
		NextPageURL    *string `json:"next_page_url"`
		Path           string  `json:"path"`
		PerPage        int     `json:"per_page"`
		PrevPageURL    *string `json:"prev_page_url"`
		To             *int    `json:"to"`
	}{
		CurrentPage:    p.CurrentPage(),
		CurrentPageURL: p.URL(p.CurrentPage()),
		Data:           nonNil(p.items),
		FirstPageURL:   p.URL(1),
		From:           from,
		NextPageURL:    p.nextURL(),
		Path:           p.pages.links.path,
		PerPage:        p.PerPage(),
		PrevPageURL:    p.pages.previousURL(),
		To:             to,
	})
}

// ScrollMetadata returns the paginator's place among its pages for
// Inertia's infinite scroll.
func (p *SimplePaginator[T]) ScrollMetadata() ScrollMetadata {
	current := p.CurrentPage()
	metadata := ScrollMetadata{PageName: p.pages.links.name, CurrentPage: current}
	if current > 1 {
		metadata.PreviousPage = current - 1
	}
	if p.hasMore {
		metadata.NextPage = current + 1
	}

	return metadata
}

// ScrollMetadata is a page's place among its pages, as Inertia's infinite
// scroll reads it: the query parameter that names a page, and its value
// for the previous, current, and next pages. A value is an int page
// number, a cursor's string, or nil when there's no such page.
type ScrollMetadata struct {
	PageName     string
	PreviousPage any
	CurrentPage  any
	NextPage     any
}
