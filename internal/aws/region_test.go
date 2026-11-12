package aws

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRegionComesFromTheEnvironmentThenTheProfileThenTheInstance(t *testing.T) {
	imds := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/latest/api/token":
			fmt.Fprint(w, "imds-token")
		case r.URL.Path == "/latest/meta-data/placement/region" && r.Header.Get("X-Aws-Ec2-Metadata-Token") == "imds-token":
			fmt.Fprint(w, "ap-southeast-2")
		default:
			http.NotFound(w, r)
		}
	}))
	defer imds.Close()
	instance := map[string]string{"AWS_REGION": "", "AWS_EC2_METADATA_DISABLED": "", "AWS_EC2_METADATA_SERVICE_ENDPOINT": imds.URL}
	profiles := "[default]\nregion = us-west-2\n\n[profile deploy]\nregion = ca-central-1\n"

	for _, tt := range []struct {
		name     string
		vars     map[string]string
		profiles string
		want     string
	}{
		{"AWS_REGION wins", map[string]string{"AWS_REGION": "eu-west-1", "AWS_DEFAULT_REGION": "eu-central-1"}, profiles, "eu-west-1"},
		{"AWS_DEFAULT_REGION", map[string]string{"AWS_REGION": "", "AWS_DEFAULT_REGION": "eu-central-1"}, profiles, "eu-central-1"},
		{"the default profile", map[string]string{"AWS_REGION": ""}, profiles, "us-west-2"},
		{"the profile AWS_PROFILE names", map[string]string{"AWS_REGION": "", "AWS_PROFILE": "deploy"}, profiles, "ca-central-1"},
		{"the instance", instance, "[default]\noutput = json\n", "ap-southeast-2"},
		{"nowhere", map[string]string{"AWS_REGION": ""}, "", "us-east-1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := testEnvironment(t, tt.vars)
			writeFile(t, env.home, ".aws/config", tt.profiles)

			if got := env.findRegion(t.Context()); got != tt.want {
				t.Errorf("findRegion() = %q, want %q", got, tt.want)
			}
		})
	}
}
