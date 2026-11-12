package storage

import (
	"net/url"
	"testing"
	"time"

	"github.com/laravel/go-framework/config"
)

// The example in AWS's guide to presigned URLs, "Authenticating Requests:
// Using Query Parameters".
func TestPresignMatchesAWSExample(t *testing.T) {
	s := signer{
		credentials: config.AWSCredentials{AccessKeyID: "AKIAIOSFODNN7EXAMPLE", SecretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"},
		region:      "us-east-1",
	}
	link := &url.URL{Scheme: "https", Host: "examplebucket.s3.amazonaws.com", Path: "/test.txt"}

	got := s.presign("GET", link, time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC), 24*time.Hour)

	want := "https://examplebucket.s3.amazonaws.com/test.txt?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Credential=AKIAIOSFODNN7EXAMPLE%2F20130524%2Fus-east-1%2Fs3%2Faws4_request&X-Amz-Date=20130524T000000Z&X-Amz-Expires=86400&X-Amz-SignedHeaders=host&X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404"
	if got != want {
		t.Errorf("presign:\n got %s\nwant %s", got, want)
	}
}
