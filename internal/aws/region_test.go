package aws

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// fakeIMDS answers the region with region, or fails with status when it's
// set.
func fakeIMDS(t *testing.T, region *string, status *int) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case *status != 0:
			http.Error(w, "", *status)
		case r.Method == http.MethodPut && r.URL.Path == "/latest/api/token":
			fmt.Fprint(w, "imds-token")
		case r.URL.Path == "/latest/meta-data/placement/region" && r.Header.Get("X-Aws-Ec2-Metadata-Token") == "imds-token":
			fmt.Fprint(w, *region)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)

	return server
}

func TestRegionComesFromTheEnvironmentThenTheProfileThenTheInstance(t *testing.T) {
	region, status := "ap-southeast-2", 0
	imds := fakeIMDS(t, &region, &status)
	instance := map[string]string{"AWS_REGION": "", "AWS_EC2_METADATA_DISABLED": "", "AWS_EC2_METADATA_SERVICE_ENDPOINT": imds.URL}
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	profiles := "[default]\nregion = us-west-2\n\n[profile deploy]\nregion = ca-central-1\n"

	for _, tt := range []struct {
		name      string
		vars      map[string]string
		profiles  string
		want      string
		wantFinal bool
	}{
		{"AWS_REGION wins", map[string]string{"AWS_REGION": "eu-west-1", "AWS_DEFAULT_REGION": "eu-central-1"}, profiles, "eu-west-1", true},
		{"AWS_DEFAULT_REGION", map[string]string{"AWS_REGION": "", "AWS_DEFAULT_REGION": "eu-central-1"}, profiles, "eu-central-1", true},
		{"the default profile", map[string]string{"AWS_REGION": ""}, profiles, "us-west-2", true},
		{"the profile AWS_PROFILE names", map[string]string{"AWS_REGION": "", "AWS_PROFILE": "deploy"}, profiles, "ca-central-1", true},
		{"the instance", instance, "[default]\noutput = json\n", "ap-southeast-2", true},
		{"metadata turned off", map[string]string{"AWS_REGION": ""}, "", "us-east-1", true},
		{"no metadata service", map[string]string{"AWS_REGION": "", "AWS_EC2_METADATA_DISABLED": "", "AWS_EC2_METADATA_SERVICE_ENDPOINT": closed.URL}, "", "us-east-1", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := testEnvironment(t, tt.vars)
			writeFile(t, env.home, ".aws/config", tt.profiles)

			if got, final := env.findRegion(t.Context(), false); got != tt.want || final != tt.wantFinal {
				t.Errorf("findRegion() = %q, %t; want %q, %t", got, final, tt.want, tt.wantFinal)
			}
		})
	}
}

// A client with an endpoint of its own, such as Cloudflare R2, never asks
// the metadata service, even on an instance whose service would answer.
func TestRegionOfACustomEndpointDoesntAskTheMetadataService(t *testing.T) {
	asked := 0
	imds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.Method == http.MethodPut {
			fmt.Fprint(w, "imds-token")
			return
		}
		fmt.Fprint(w, "ap-southeast-2")
	}))
	t.Cleanup(imds.Close)
	env := testEnvironment(t, map[string]string{"AWS_REGION": "", "AWS_EC2_METADATA_DISABLED": "", "AWS_EC2_METADATA_SERVICE_ENDPOINT": imds.URL})
	cache := &regionCache{env: env, offAWS: true}

	if got := cache.get(); got != "us-east-1" || !cache.final || asked != 0 {
		t.Errorf("get() = %q, final %t, after %d metadata requests; want us-east-1, final, and no requests", got, cache.final, asked)
	}

	configured := testEnvironment(t, map[string]string{"AWS_REGION": "auto", "AWS_EC2_METADATA_DISABLED": "", "AWS_EC2_METADATA_SERVICE_ENDPOINT": imds.URL})
	if got, _ := configured.findRegion(t.Context(), true); got != "auto" || asked != 0 {
		t.Errorf("with AWS_REGION=auto, findRegion() = %q after %d metadata requests; want auto and none", got, asked)
	}
}

// A metadata service that fails, rather than being absent, is asked again
// once the retry window has passed, and the region it then answers is kept.
func TestRegionAsksTheMetadataServiceAgainAfterAFailure(t *testing.T) {
	region, status := "eu-west-1", http.StatusServiceUnavailable
	imds := fakeIMDS(t, &region, &status)
	env := testEnvironment(t, map[string]string{"AWS_REGION": "", "AWS_EC2_METADATA_DISABLED": "", "AWS_EC2_METADATA_SERVICE_ENDPOINT": imds.URL})
	now := time.Now()
	env.now = func() time.Time { return now }
	cache := &regionCache{env: env}

	if got := cache.get(); got != "us-east-1" {
		t.Fatalf("while the metadata service fails, get() = %q, want us-east-1", got)
	}
	status = 0
	if got := cache.get(); got != "us-east-1" {
		t.Errorf("within the retry window, get() = %q, want us-east-1", got)
	}
	now = now.Add(regionRetry)
	if got := cache.get(); got != "eu-west-1" {
		t.Errorf("after the retry window, get() = %q, want eu-west-1", got)
	}
	status, now = http.StatusServiceUnavailable, now.Add(time.Hour)
	if got := cache.get(); got != "eu-west-1" {
		t.Errorf("once found, get() = %q, want eu-west-1 kept", got)
	}
}
