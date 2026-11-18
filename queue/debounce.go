package queue

import (
	"context"
	"time"

	"github.com/laravel/go-framework/internal/scope"
)

// minDebounceTTL keeps a debounce ID's latest dispatch long enough to
// outlive short debounces.
const minDebounceTTL = 5 * time.Minute

func debounceKeys(job, id string) (latest, waitingSince string) {
	return "laravel:debounce:" + job + ":" + id, "laravel:debounce-wait:" + job + ":" + id
}

// claimDebounce records p as its debounce ID's latest dispatch and returns
// the delay it waits. Once the oldest waiting dispatch has waited MaxWait,
// p runs without waiting and replaces none. The returned release undoes
// the claim when the push fails.
func (q *Queue) claimDebounce(ctx context.Context, p *payload, delay time.Duration) (time.Duration, func(ctx context.Context), error) {
	d := q.shared.byName[p.Job]
	if p.DebounceID == "" || d == nil || d.options.DebounceFor <= 0 {
		return delay, nil, nil
	}
	c := q.shared.cache
	latest, waitingSince := debounceKeys(p.Job, p.DebounceID)
	ttl := max(10*d.options.DebounceFor, minDebounceTTL)
	if err := c.Put(ctx, latest, p.ID, ttl); err != nil {
		return 0, nil, err
	}

	waited := false
	if maxWait := d.options.MaxWait; maxWait > 0 {
		now := scope.Now(ctx).Unix()
		added, err := c.Add(ctx, waitingSince, now, max(ttl, maxWait+d.options.DebounceFor))
		if err != nil {
			return 0, nil, err
		}
		if !added {
			since, ok, err := cacheGet[int64](ctx, q, waitingSince)
			if err != nil {
				return 0, nil, err
			}
			if ok && now-since >= int64(maxWait/time.Second) {
				if err := c.Forget(ctx, waitingSince); err != nil {
					return 0, nil, err
				}
				waited = true
			}
		}
	}
	if waited {
		p.DebounceID = ""
	}
	if delay == 0 && !waited {
		delay = d.options.DebounceFor
	}
	release := func(ctx context.Context) {
		if current, ok, _ := cacheGet[JobID](ctx, q, latest); ok && current == p.ID {
			_ = c.Forget(ctx, latest)
		}
	}

	return delay, release, nil
}

// superseded reports whether a later dispatch with p's debounce ID is
// waiting, so p is removed without running.
func (q *Queue) superseded(ctx context.Context, p *payload) bool {
	if p.DebounceID == "" {
		return false
	}
	latest, waitingSince := debounceKeys(p.Job, p.DebounceID)
	current, ok, err := cacheGet[JobID](ctx, q, latest)
	if err != nil {
		q.shared.logger.WarnContext(ctx, "queue: a debounced job couldn't be checked in the cache", "error", err)
		return false
	}
	if ok && current != p.ID {
		return true
	}
	_ = q.shared.cache.Forget(ctx, waitingSince)

	return false
}

func cacheGet[T any](ctx context.Context, q *Queue, key string) (T, bool, error) {
	return q.shared.cache.Get[T](ctx, key)
}
