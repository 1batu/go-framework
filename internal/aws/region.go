package aws

import (
	"cmp"
	"context"
	"strings"
	"sync"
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
// for the metadata service.
func Region(configured string) func() string {
	if configured != "" {
		return func() string { return configured }
	}
	env := systemEnvironment()

	return sync.OnceValue(func() string {
		ctx, cancel := context.WithTimeout(context.Background(), regionTimeout)
		defer cancel()

		return env.findRegion(ctx)
	})
}

// regionTimeout bounds asking the metadata service for the region.
const regionTimeout = 5 * time.Second

func (e environment) findRegion(ctx context.Context) string {
	if region := e.region(); region != "" {
		return region
	}
	if p, err := e.loadProfiles(); err == nil {
		if region := p.profiles[cmp.Or(e.getenv("AWS_PROFILE"), "default")]["region"]; region != "" {
			return region
		}
	}
	if read, err := e.metadata(ctx); err == nil {
		if region, err := read("placement/region"); err == nil && strings.TrimSpace(string(region)) != "" {
			return strings.TrimSpace(string(region))
		}
	}

	return "us-east-1"
}
