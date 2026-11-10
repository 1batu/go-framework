package web

import (
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"

	"github.com/laravel/go-framework/validation"
)

// Validate binds the request's input into the struct that dst points to, as
// [Request.Bind] does, and checks it against the struct's rules. The struct
// declares its rules with a Rules method, and may name its fields in
// messages with Labels and replace messages with Messages:
//
//	func (StorePost) Rules() validation.Rules {
//		return validation.Rules{
//			"title": {rule.Required, rule.Max(255)},
//		}
//	}
//
//	var form StorePost
//	if err := r.Validate(&form); err != nil {
//		return web.Fail(err)
//	}
//
// More rules, such as ones that depend on the request, are added to the
// struct's own. Input that fails is an [InputError]: pass it to [Fail],
// and a form goes back to its page with the errors, while a request that
// expects JSON gets a 422.
//
// Validate panics when a rule names a field the struct doesn't have.
func (r *Request) Validate(dst any, more ...validation.Rules) error {
	return r.ValidateIn("", dst, more...)
}

// ValidateIn is [Request.Validate] for one of several forms on a page. Its
// errors go in the named bag, so each form shows only its own.
func (r *Request) ValidateIn(bag string, dst any, more ...validation.Rules) error {
	v := validation.Validator{Rules: validation.Rules{}}
	if form, ok := dst.(interface{ Rules() validation.Rules }); ok {
		maps.Copy(v.Rules, form.Rules())
	}
	for _, rules := range more {
		for key, added := range rules {
			v.Rules[key] = slices.Concat(v.Rules[key], added)
		}
	}
	if form, ok := dst.(interface{ Messages() validation.Messages }); ok {
		v.Messages = form.Messages()
	}
	if form, ok := dst.(interface{ Labels() validation.Labels }); ok {
		v.Labels = form.Labels()
	}

	return r.check(bag, dst, v)
}

// check binds the input into dst and runs the validator, and reports every
// problem as one InputError.
func (r *Request) check(bag string, dst any, v validation.Validator) error {
	if err := r.ParseInput(); err != nil {
		return err
	}

	target := reflect.ValueOf(dst)
	if target.Kind() != reflect.Pointer || target.IsNil() {
		panic(fmt.Sprintf("web: Bind and Validate need a non-nil pointer, not %T", dst))
	}

	in := r.state.input
	b := binder{files: in.files, problems: map[string][]string{}, label: v.Labels.For}
	b.decode(target.Elem(), in.data, "")

	files := make(map[string][]validation.File, len(in.files))
	for path, uploads := range in.files {
		for _, upload := range uploads {
			files[path] = append(files[path], uploadFile{upload})
		}
	}

	failed, err := v.Validate(r.Context(), validation.Input{
		Data:    in.data,
		Files:   files,
		Type:    target.Elem().Type(),
		Invalid: b.problems,
	})
	if err != nil {
		return err
	}
	if len(failed) == 0 {
		return nil
	}

	invalid := &InputError{Fields: make(map[string][]string, len(failed)), Bag: bag}
	var messages []string
	for _, field := range failed {
		invalid.Fields[field.Field] = field.Messages
		messages = append(messages, field.Messages...)
	}
	invalid.Message = summarize(messages)

	return invalid
}

// uploadFile is an upload as the file rules see it.
type uploadFile struct {
	upload *Upload
}

func (f uploadFile) Name() string                 { return f.upload.Name }
func (f uploadFile) Size() int64                  { return f.upload.Size }
func (f uploadFile) ContentType() string          { return f.upload.ContentType() }
func (f uploadFile) Extension() string            { return f.upload.Extension() }
func (f uploadFile) Open() (io.ReadCloser, error) { return f.upload.Open() }
