package maintenance

import (
	"testing"
	"time"
)

// classic is the cookie Laravel Classic sets for the secret let-me-in,
// expiring at 1794268800.
const classic = "eyJleHBpcmVzX2F0IjoxNzk0MjY4ODAwLCJtYWMiOiI2MmY3OTRlMTM5OWE1OTRhMGUwOThiZWIxYzZiNDMwN2JlY2E0YWUzMzQ0MDFkNGExMGVhNThhYTlmMDcxZTNlIn0="

func TestTheBypassCookieMatchesLaravelClassics(t *testing.T) {
	expires := time.Unix(1794268800, 0)

	if got := BypassCookie("let-me-in", expires).Value; got != classic {
		t.Errorf("BypassCookie = %s, want %s", got, classic)
	}
	if !ValidBypass(classic, "let-me-in", expires) {
		t.Error("the cookie isn't valid at its expiry")
	}
	if ValidBypass(classic, "let-me-in", expires.Add(time.Second)) {
		t.Error("the cookie is valid after its expiry")
	}
	if ValidBypass(classic, "another-secret", expires) {
		t.Error("the cookie is valid for another secret")
	}
	if ValidBypass("not base64!", "let-me-in", expires) {
		t.Error("a malformed cookie is valid")
	}
}
