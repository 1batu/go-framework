package pagination

import (
	"cmp"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// A Cursor marks where a cursor page starts: the values one row holds in
// the columns that the query is ordered by. The page holds the rows after
// that row, or the rows before it when Before is set, as the link to a
// previous page does. The zero Cursor reads the first page.
type Cursor struct {
	// Values are the row's values, by column, with each column as the
	// query's order names it, such as posts.id. A value is a bool, an
	// integer, a float, a string, a []byte, or a time.Time.
	Values map[string]any
	// Before makes the page hold the rows before the row instead of the
	// rows after it.
	Before bool
}

// IsZero reports whether c is the zero Cursor, which reads the first page.
func (c Cursor) IsZero() bool {
	return len(c.Values) == 0
}

var errCursor = errors.New("pagination: the text isn't a cursor")

// ParseCursor reads a cursor that [Cursor.String] wrote, such as one from a
// page URL. Text that isn't a cursor is an error, which r.Page reads as the
// first page.
func ParseCursor(text string) (Cursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(text, "="))
	if err != nil {
		return Cursor{}, errCursor
	}

	var fields map[string]jsontext.Value
	if err := json.Unmarshal(decoded, &fields); err != nil {
		return Cursor{}, errCursor
	}
	next, ok := fields["_pointsToNextItems"]
	if !ok || next.Kind() != 't' && next.Kind() != 'f' {
		return Cursor{}, errCursor
	}
	delete(fields, "_pointsToNextItems")
	if len(fields) == 0 {
		return Cursor{}, errCursor
	}

	c := Cursor{Values: make(map[string]any, len(fields)), Before: next.Kind() == 'f'}
	for column, field := range fields {
		value, ok := decodeValue(field)
		if !ok {
			return Cursor{}, errCursor
		}
		c.Values[column] = value
	}

	return c, nil
}

// decodeValue returns the value that encodeValue wrote.
func decodeValue(field jsontext.Value) (any, bool) {
	switch field.Kind() {
	case 't', 'f':
		return field.Kind() == 't', true
	case '"':
		var s string
		err := json.Unmarshal(field, &s)
		return s, err == nil
	case '0':
		number := string(field)
		if !strings.ContainsAny(number, ".eE") {
			if n, err := strconv.ParseInt(number, 10, 64); err == nil {
				return n, true
			}
			if n, err := strconv.ParseUint(number, 10, 64); err == nil {
				return n, true
			}
		}
		f, err := strconv.ParseFloat(number, 64)
		return f, err == nil
	case '{':
		var tagged map[string]string
		if err := json.Unmarshal(field, &tagged); err != nil || len(tagged) != 1 {
			return nil, false
		}
		if text, ok := tagged["time"]; ok {
			t, err := time.Parse(time.RFC3339Nano, text)
			return t, err == nil
		}
		if text, ok := tagged["bytes"]; ok {
			b, err := base64.StdEncoding.DecodeString(text)
			return b, err == nil
		}
	}

	return nil, false
}

// String returns the cursor as text for a URL: URL-safe base64 of a JSON
// object with each column's value and _pointsToNextItems, as Laravel
// writes it. A time and a []byte, which JSON has no type for, are objects
// that name their type, as in {"time": "2026-11-10T12:00:00Z"}, so they
// bind as that type again. The zero Cursor is "".
func (c Cursor) String() string {
	if c.IsZero() {
		return ""
	}

	fields := make(map[string]any, len(c.Values)+1)
	for column, value := range c.Values {
		fields[column] = encodeValue(value)
	}
	fields["_pointsToNextItems"] = !c.Before
	encoded, err := json.Marshal(fields, json.Deterministic(true))
	if err != nil {
		panic("pagination: a cursor holds a value JSON can't encode: " + err.Error())
	}

	return base64.RawURLEncoding.EncodeToString(encoded)
}

func encodeValue(value any) any {
	switch value := value.(type) {
	case time.Time:
		return map[string]string{"time": value.Format(time.RFC3339Nano)}
	case []byte:
		return map[string]string{"bytes": base64.StdEncoding.EncodeToString(value)}
	}

	return value
}

// A CursorPaginator is a page of items that starts after the last item of
// the previous page, or before the first item of the next one. A query's
// CursorPaginate returns one.
//
// It encodes as JSON with the items under data, and with path, per_page,
// next_cursor, next_page_url, prev_cursor, and prev_page_url.
type CursorPaginator[T any] struct {
	items    []T
	size     int
	cursor   Cursor
	previous Cursor
	next     Cursor
	links    links
}

// NewCursor returns the cursor page of items that page asks for, with
// previous and next as the cursors of the pages before and after it, or
// zero when there's no such page. A query's CursorPaginate works them out
// from the rows it reads.
func NewCursor[T any](items []T, page Page, previous, next Cursor) *CursorPaginator[T] {
	return &CursorPaginator[T]{
		items:    items,
		size:     page.size(),
		cursor:   page.Cursor,
		previous: previous,
		next:     next,
		links:    newLinks(page, cmp.Or(page.Name, "cursor")),
	}
}

// Items returns the items on the page.
func (p *CursorPaginator[T]) Items() []T {
	return p.items
}

// Map returns the paginator with each item replaced by what fn returns.
func (p *CursorPaginator[T]) Map[U any](fn func(T) U) *CursorPaginator[U] {
	return &CursorPaginator[U]{items: mapItems(p.items, fn), size: p.size, cursor: p.cursor, previous: p.previous, next: p.next, links: p.links}
}

// PerPage returns how many items a page holds.
func (p *CursorPaginator[T]) PerPage() int {
	return p.size
}

// OnFirstPage reports whether no page comes before this one.
func (p *CursorPaginator[T]) OnFirstPage() bool {
	return p.previous.IsZero()
}

// HasMorePages reports whether a page follows this one.
func (p *CursorPaginator[T]) HasMorePages() bool {
	return !p.next.IsZero()
}

// PreviousCursor returns the cursor of the previous page, or the zero
// Cursor on the first page.
func (p *CursorPaginator[T]) PreviousCursor() Cursor {
	return p.previous
}

// NextCursor returns the cursor of the next page, or the zero Cursor on
// the last page.
func (p *CursorPaginator[T]) NextCursor() Cursor {
	return p.next
}

// PreviousPageURL returns the previous page's URL, or "" on the first page.
func (p *CursorPaginator[T]) PreviousPageURL() string {
	return deref(p.url(p.previous))
}

// NextPageURL returns the next page's URL, or "" on the last page.
func (p *CursorPaginator[T]) NextPageURL() string {
	return deref(p.url(p.next))
}

func (p *CursorPaginator[T]) url(c Cursor) *string {
	if c.IsZero() {
		return nil
	}
	link := p.links.url(c.String())

	return &link
}

// WithQueryString returns the paginator with the request's query
// parameters kept in page URLs.
func (p *CursorPaginator[T]) WithQueryString() *CursorPaginator[T] {
	c := *p
	c.links = p.links.with(p.links.request)

	return &c
}

// Appends returns the paginator with values added to page URLs.
func (p *CursorPaginator[T]) Appends(values url.Values) *CursorPaginator[T] {
	c := *p
	c.links = p.links.with(values)

	return &c
}

// WithPath returns the paginator with page URLs built from path instead
// of the request's URL.
func (p *CursorPaginator[T]) WithPath(path string) *CursorPaginator[T] {
	c := *p
	c.links.path = path

	return &c
}

// MarshalJSON encodes the paginator in Laravel's shape.
func (p *CursorPaginator[T]) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Data        []T     `json:"data"`
		Path        string  `json:"path"`
		PerPage     int     `json:"per_page"`
		NextCursor  *string `json:"next_cursor"`
		NextPageURL *string `json:"next_page_url"`
		PrevCursor  *string `json:"prev_cursor"`
		PrevPageURL *string `json:"prev_page_url"`
	}{
		Data:        nonNil(p.items),
		Path:        p.links.path,
		PerPage:     p.size,
		NextCursor:  encoded(p.next),
		NextPageURL: p.url(p.next),
		PrevCursor:  encoded(p.previous),
		PrevPageURL: p.url(p.previous),
	})
}

func encoded(c Cursor) *string {
	if c.IsZero() {
		return nil
	}
	text := c.String()

	return &text
}

// ScrollMetadata returns the paginator's place among its pages for
// Inertia's infinite scroll. The current page is its cursor, or 1 on the
// first page.
func (p *CursorPaginator[T]) ScrollMetadata() ScrollMetadata {
	metadata := ScrollMetadata{PageName: p.links.name, CurrentPage: 1}
	if !p.OnFirstPage() {
		metadata.CurrentPage = p.cursor.String()
	}
	if !p.previous.IsZero() {
		metadata.PreviousPage = p.previous.String()
	}
	if !p.next.IsZero() {
		metadata.NextPage = p.next.String()
	}

	return metadata
}
