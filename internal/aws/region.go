package aws

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Region returns a function that reports the region requests go to:
// configured, unless it's empty, or else the region the AWS SDKs find, from
//
//  1. AWS_REGION, or AWS_DEFAULT_REGION.
//  2. The region of the profile that AWS_PROFILE names, or of the default
//     profile, in the shared config and credentials files.
//  3. The EC2 instance metadata service, unless AWS_EC2_METADATA_DISABLED
//     is true.
//
// and us-east-1 when none of them has one. The function looks the region up
// the first time it's called, so a client that sends nothing doesn't wait
// for the metadata service. When the metadata service fails, such as with a
// timeout, the function reports us-east-1 and asks again a minute later. A
// host with no metadata service, which refuses the connection, isn't asked
// again.
func Region(configured string) func() string {
	if configured != "" {
		return func() string { return configured }
	}

	return (&regionCache{env: systemEnvironment()}).get
}

const (
	// regionTimeout bounds asking the metadata service for the region.
	regionTimeout = 5 * time.Second
	// regionRetry is how long a failed lookup's us-east-1 is kept before
	// the metadata service is asked again.
	regionRetry = time.Minute
)

// A regionCache keeps the region it found, and keeps us-east-1 after a
// lookup that failed only until regionRetry has passed.
type regionCache struct {
	env environment

	mu      sync.Mutex
	region  string
	final   bool
	retryAt time.Time
}

// get holds the lock while it asks, so callers at the same time share one
// lookup.
func (c *regionCache) get() string {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.final || c.region != "" && c.env.now().Before(c.retryAt) {
		return c.region
	}
	ctx, cancel := context.WithTimeout(context.Background(), regionTimeout)
	defer cancel()

	c.region, c.final = c.env.findRegion(ctx)
	c.retryAt = c.env.now().Add(regionRetry)

	return c.region
}

// findRegion returns the region, and whether it's final. A region from the
// environment, a profile, or the metadata service is final, and so is
// us-east-1 on a host with no metadata service. us-east-1 after the metadata
// service failed in another way isn't.
func (e environment) findRegion(ctx context.Context) (string, bool) {
	if region := e.region(); region != "" {
		return region, true
	}
	if p, err := e.loadProfiles(); err == nil {
		if region := p.profiles[cmp.Or(e.getenv("AWS_PROFILE"), "default")]["region"]; region != "" {
			return region, true
		}
	}
	if e.metadataDisabled() {
		return "us-east-1", true
	}
	read, err := e.metadata(ctx)
	if err != nil {
		return "us-east-1", errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH)
	}
	if region, err := read("placement/region"); err == nil && strings.TrimSpace(string(region)) != "" {
		return strings.TrimSpace(string(region)), true
	}

	return "us-east-1", false
}
