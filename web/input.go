package web

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/laravel/go-framework/internal/dot"
)

// input is a request's query and body, merged. The body is read the first
// time something asks for input.
type input struct {
	query      map[string]any
	data       map[string]any
	files      map[string][]*Upload
	loaded     bool
	err        error
	transforms []func(key string, value any) any
}

// ParseInput reads the request's body: JSON, a form, or a multipart form.
// The router calls it before a route's handler runs, so a body that is
// malformed or too large fails the request before your code sees it. It is
// safe to call again.
func (r *Request) ParseInput() error {
	in := &r.state.input
	if in.loaded {
		return in.err
	}
	in.loaded = true

	body, err := r.readBody()
	if err != nil {
		in.err = err
		return err
	}

	in.transform(body)
	in.data = dot.Clone(r.queryInput())
	maps.Copy(in.data, body)

	return nil
}

// queryInput returns the query string's input, which is all the input known
// before the body is read.
func (r *Request) queryInput() map[string]any {
	in := &r.state.input
	if in.query == nil {
		in.query = nest(r.URL.Query())
		in.transform(in.query)
	}

	return in.query
}

// data returns the merged input. A body that can't be read leaves only the
// query, and the router fails the request with the body's error.
func (r *Request) data() map[string]any {
	if err := r.ParseInput(); err != nil {
		return r.queryInput()
	}

	return r.state.input.data
}

func (r *Request) readBody() (map[string]any, error) {
	if r.Body == nil || r.Body == http.NoBody {
		return nil, nil
	}

	mediaType, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch {
	case isJSON(mediaType):
		return r.readJSON()
	case mediaType == "application/x-www-form-urlencoded":
		return r.readForm()
	case mediaType == "multipart/form-data":
		return r.readMultipart(params["boundary"])
	}

	return nil, nil
}

// buffer reads the whole body and leaves it readable again, so a handler can
// still verify a webhook's signature against the raw bytes.
func (r *Request) buffer() ([]byte, error) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, bodyError(err)
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))

	return raw, nil
}

func bodyError(err error) error {
	var withStatus *Error
	if errors.As(err, &withStatus) {
		return err
	}

	return &Error{Status: http.StatusBadRequest, Message: "The request body could not be read.", Err: err}
}

func (r *Request) readJSON() (map[string]any, error) {
	raw, err := r.buffer()
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil, err
	}

	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, &Error{Status: http.StatusBadRequest, Message: "The request body is not valid JSON.", Err: err}
	}

	// Only an object has fields. An array or a scalar is still valid JSON,
	// and a handler can decode it from the body itself.
	object, _ := value.(map[string]any)

	return object, nil
}

func (r *Request) readForm() (map[string]any, error) {
	raw, err := r.buffer()
	if err != nil {
		return nil, err
	}
	if limit := r.state.limits.Fields; limit >= 0 && bytes.Count(raw, []byte("&")) >= limit {
		return nil, tooManyFields(limit)
	}

	values, err := url.ParseQuery(string(raw))
	if err != nil {
		return nil, &Error{Status: http.StatusBadRequest, Message: "The request body is not a valid form.", Err: err}
	}

	return nest(values), nil
}

func (r *Request) readMultipart(boundary string) (map[string]any, error) {
	if boundary == "" {
		return nil, &Error{Status: http.StatusBadRequest, Message: "The multipart body has no boundary."}
	}

	limits := r.state.limits
	reader := multipart.NewReader(r.Body, boundary)
	values := url.Values{}
	files := map[string][]*Upload{}
	fields, uploads := 0, 0
	var text int64

	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, bodyError(err)
		}

		if part.FileName() == "" {
			if isFileInput(part) {
				// A browser sends a file input left empty as a file
				// without a name, which is no file.
				continue
			}
			if fields++; limits.Fields >= 0 && fields > limits.Fields {
				return nil, tooManyFields(limits.Fields)
			}
			// Text fields are held in memory, so together they get the
			// body limit, not the larger one for uploads.
			var field io.Reader = part
			if limits.Body >= 0 {
				field = io.LimitReader(part, limits.Body-text+1)
			}
			value, err := io.ReadAll(field)
			if err != nil {
				return nil, bodyError(err)
			}
			if text += int64(len(value)); limits.Body >= 0 && text > limits.Body {
				return nil, tooLarge(limits.Body)
			}
			values.Add(part.FormName(), string(value))
			continue
		}

		if uploads++; limits.Files >= 0 && uploads > limits.Files {
			return nil, &Error{Status: http.StatusRequestEntityTooLarge, Message: fmt.Sprintf("The request may not upload more than %s.", count(limits.Files, "file"))}
		}
		file, err := r.saveUpload(part)
		if err != nil {
			return nil, err
		}
		key := strings.Join(segments(part.FormName()), ".")
		key = strings.TrimSuffix(key, ".")
		files[key] = append(files[key], file)
	}

	r.state.input.files = files

	return nest(values), nil
}

func isFileInput(part *multipart.Part) bool {
	_, params, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
	_, named := params["filename"]

	return named
}

// saveUpload copies an uploaded file to a temporary file, which is removed
// once the response has been sent.
func (r *Request) saveUpload(part *multipart.Part) (*Upload, error) {
	temp, err := os.CreateTemp("", "laravel-upload-*")
	if err != nil {
		return nil, err
	}
	r.OnFinish(func() { os.Remove(temp.Name()) })

	size, err := io.Copy(temp, part)
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, bodyError(err)
	}

	// The client chooses the name, so only its last element is kept.
	name := filepath.Base(strings.ReplaceAll(part.FileName(), `\`, "/"))

	return &Upload{Name: name, Size: size, path: temp.Name()}, nil
}

func tooManyFields(limit int) error {
	return &Error{Status: http.StatusRequestEntityTooLarge, Message: fmt.Sprintf("The request may not have more than %s.", count(limit, "field"))}
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}

	return strconv.Itoa(n) + " " + noun + "s"
}

// nest turns form values into nested input: user[name] becomes the name key
// of the user map, and tags[] appends to the tags list.
func nest(values url.Values) map[string]any {
	data := map[string]any{}
	for _, key := range slices.Sorted(maps.Keys(values)) {
		for _, value := range values[key] {
			data = assign(data, segments(key), value).(map[string]any)
		}
	}

	return data
}

// segments splits a form field's name into its path: user[name] is user and
// name, and tags[] is tags and "".
func segments(name string) []string {
	open := strings.IndexByte(name, '[')
	if open <= 0 || !strings.HasSuffix(name, "]") {
		return []string{name}
	}

	path := []string{name[:open]}
	for part := range strings.SplitSeq(name[open+1:len(name)-1], "][") {
		path = append(path, part)
	}

	return path
}

func assign(current any, path []string, value any) any {
	if len(path) == 0 {
		return value
	}

	if path[0] == "" {
		list, _ := current.([]any)
		return append(list, assign(nil, path[1:], value))
	}

	node, ok := current.(map[string]any)
	if !ok {
		node = map[string]any{}
	}
	node[path[0]] = assign(node[path[0]], path[1:], value)

	return node
}

func (in *input) transform(data map[string]any) {
	for _, transform := range in.transforms {
		transformMap(data, "", transform)
	}
}

func transformMap(data map[string]any, prefix string, transform func(string, any) any) {
	for key, value := range data {
		data[key] = transformValue(value, prefix+key, transform)
	}
}

func transformValue(value any, key string, transform func(string, any) any) any {
	switch value := value.(type) {
	case map[string]any:
		transformMap(value, key+".", transform)
		return value
	case []any:
		for i, item := range value {
			value[i] = transformValue(item, key+"."+strconv.Itoa(i), transform)
		}
		return value
	default:
		return transform(key, value)
	}
}

// Transform applies a function to every input value, now and when the body
// is read. The function gets a value's dot path and returns the value to
// keep. Middleware uses it to clean input without reading the body early.
func (r *Request) Transform(transform func(key string, value any) any) {
	in := &r.state.input
	in.transforms = append(in.transforms, transform)
	for _, data := range []map[string]any{in.query, in.data} {
		if data != nil {
			transformMap(data, "", transform)
		}
	}
}

// All returns the request's input: the query string merged with the body.
func (r *Request) All() map[string]any {
	return dot.Clone(r.data())
}

// Input returns the input value at key, or nil. The key is a dot path, so
// "user.name" reads a nested field and "tags.0" reads the first of a list.
func (r *Request) Input(key string) any {
	value, _ := dot.Get(r.data(), key)

	return value
}

// Query returns the query string's value at key, or "", for a value that
// must not come from the body. Like [Request.Input], it takes a dot path
// and reads the value as middleware such as TrimStrings left it.
func (r *Request) Query(key string) string {
	value, _ := dot.Get(r.queryInput(), key)
	text, _ := value.(string)

	return text
}

// String returns the input at key as a string, or "" when there is none.
func (r *Request) String(key string) string {
	switch value := r.Input(key).(type) {
	case string:
		return value
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(value)
	}

	return ""
}

// Int returns the input at key as an integer, or 0 when it isn't one. For a
// default, use cmp.Or(r.Int("per_page"), 15).
func (r *Request) Int(key string) int {
	switch value := r.Input(key).(type) {
	case string:
		number, _ := strconv.Atoi(strings.TrimSpace(value))
		return number
	case float64:
		if value == float64(int(value)) {
			return int(value)
		}
	}

	return 0
}

// Bool reports whether the input at key is true, 1, "1", "true", "on", or
// "yes", which covers checkboxes and JSON alike.
func (r *Request) Bool(key string) bool {
	switch value := r.Input(key).(type) {
	case bool:
		return value
	case float64:
		return value == 1
	case string:
		return slices.Contains([]string{"1", "true", "on", "yes"}, strings.ToLower(value))
	}

	return false
}

// Has reports whether the input has every one of the keys.
func (r *Request) Has(keys ...string) bool {
	data := r.data()

	return !slices.ContainsFunc(keys, func(key string) bool {
		_, ok := dot.Get(data, key)
		return !ok
	})
}

// HasAny reports whether the input has at least one of the keys.
func (r *Request) HasAny(keys ...string) bool {
	return slices.ContainsFunc(keys, func(key string) bool { return r.Has(key) })
}

// Missing reports whether the input lacks key.
func (r *Request) Missing(key string) bool {
	return !r.Has(key)
}

// Filled reports whether the input has key with a value other than nil and
// the empty string.
func (r *Request) Filled(key string) bool {
	value := r.Input(key)

	return value != nil && value != ""
}

// Only returns the input at the given keys, leaving out those it lacks.
func (r *Request) Only(keys ...string) map[string]any {
	data, only := r.data(), map[string]any{}
	for _, key := range keys {
		if value, ok := dot.Get(data, key); ok {
			dot.Set(only, key, value)
		}
	}

	return dot.Clone(only)
}

// Except returns the input without the given keys.
func (r *Request) Except(keys ...string) map[string]any {
	except := r.All()
	for _, key := range keys {
		dot.Forget(except, key)
	}

	return except
}

// Merge adds values to the input, replacing the keys it already has. It
// reads the body first, so the body can't undo the change.
func (r *Request) Merge(values map[string]any) {
	maps.Copy(r.data(), values)
}

// Replace swaps the whole input for values.
func (r *Request) Replace(values map[string]any) {
	r.data()
	r.state.input.data = values
}

// File returns the uploaded file at key, or nil when there is none.
func (r *Request) File(key string) *Upload {
	if files := r.Files(key); len(files) > 0 {
		return files[0]
	}

	return nil
}

// Files returns the files uploaded at key, as a field named photos[] sends.
func (r *Request) Files(key string) []*Upload {
	r.data()

	return r.state.input.files[key]
}

// HasFile reports whether a file was uploaded at key.
func (r *Request) HasFile(key string) bool {
	return r.File(key) != nil
}

// limitedBody enforces the request's body limit as the body is read. It
// reads the limit late, so middleware on the matched route can still raise
// or lower it.
type limitedBody struct {
	body  io.ReadCloser
	state *state
	read  int64
	form  bool
	err   error
}

func (b *limitedBody) limit() int64 {
	if b.form {
		return b.state.limits.Uploads
	}

	return b.state.limits.Body
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}

	n, err := b.body.Read(p)
	b.read += int64(n)
	if limit := b.limit(); limit >= 0 && b.read > limit {
		// The bytes past the limit are withheld, so a parser that buffers
		// its reads can't finish the body before it sees the error.
		n -= int(min(b.read-limit, int64(n)))
		b.err = tooLarge(limit)

		return n, b.err
	}

	return n, err
}

func tooLarge(limit int64) error {
	return &Error{Status: http.StatusRequestEntityTooLarge, Message: fmt.Sprintf("The request body may not be larger than %s.", size(limit))}
}

func (b *limitedBody) Close() error {
	return b.body.Close()
}

func size(bytes int64) string {
	switch {
	case bytes >= 1<<20 && bytes%(1<<20) == 0:
		return fmt.Sprintf("%d MB", bytes>>20)
	case bytes >= 1<<10 && bytes%(1<<10) == 0:
		return fmt.Sprintf("%d KB", bytes>>10)
	}

	return fmt.Sprintf("%d bytes", bytes)
}
