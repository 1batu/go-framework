package laraveltest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// reports records the errors an application reports, in a request or
// outside one, such as in a job or a command.
type reports struct {
	mu   sync.Mutex
	errs []error
}

// around returns a report hook that records each error, then calls hook.
func (r *reports) around(hook func(ctx context.Context, err error)) func(ctx context.Context, err error) {
	return func(ctx context.Context, err error) {
		r.mu.Lock()
		r.errs = append(r.errs, err)
		r.mu.Unlock()
		if hook != nil {
			hook(ctx, err)
		}
	}
}

func (r *reports) all() []error {
	r.mu.Lock()
	defer r.mu.Unlock()

	return slices.Clone(r.errs)
}

// AssertReported checks that the application has reported an error that
// matches target, as [errors.Is] matches it, during the test. It sees every
// report, in a request or outside one, such as one from laravel.Report in a
// job that the test ran:
//
//	client.Attempt(jobs.IndexPost{PostID: post.ID}).AssertSucceeded()
//	client.AssertReported(search.ErrUnavailable)
func (c *Client) AssertReported(target error) *Client {
	c.t.Helper()

	reported := c.reported.all()
	if !slices.ContainsFunc(reported, func(err error) bool { return errors.Is(err, target) }) {
		c.t.Errorf("the application reported %s, want %v among them", describeReports(reported), target)
	}

	return c
}

// AssertNothingReported checks that the application has reported no error
// during the test.
func (c *Client) AssertNothingReported() *Client {
	c.t.Helper()

	if reported := c.reported.all(); len(reported) > 0 {
		c.t.Errorf("the application reported %s, want none", describeReports(reported))
	}

	return c
}

func describeReports(errs []error) string {
	if len(errs) == 0 {
		return "no errors"
	}

	described := make([]string, len(errs))
	for i, err := range errs {
		described[i] = fmt.Sprintf("%T %q", err, err.Error())
	}

	return strings.Join(described, ", ")
}
