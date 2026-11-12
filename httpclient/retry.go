package httpclient

import "time"

// retry is how often a client tries a request, and how long it waits
// between attempts.
type retry struct {
	times int
	waits []time.Duration
}

// wait returns how long to wait after this attempt, from 1: each wait in
// turn, then the last again.
func (r retry) wait(attempt int) time.Duration {
	if len(r.waits) == 0 {
		return 0
	}

	return r.waits[min(attempt, len(r.waits))-1]
}
