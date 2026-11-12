package storage

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/laravel/go-framework/config"
)

// unsignedPayload stands in for a body's hash, so bodies stream without
// being read twice.
const unsignedPayload = "UNSIGNED-PAYLOAD"

// A signer signs requests to S3 with AWS Signature Version 4.
type signer struct {
	credentials config.AWSCredentials
	region      string
}

// sign adds the Authorization header to req, signing its host and its
// x-amz-* headers.
func (s signer) sign(req *http.Request, now time.Time) {
	stamp := now.UTC().Format("20060102T150405Z")
	req.Header.Set("X-Amz-Date", stamp)
	req.Header.Set("X-Amz-Content-Sha256", unsignedPayload)
	if s.credentials.SessionToken != "" {
		req.Header.Set("X-Amz-Security-Token", s.credentials.SessionToken)
	}

	headers := map[string]string{"host": req.URL.Host}
	for name, values := range req.Header {
		if name := strings.ToLower(name); strings.HasPrefix(name, "x-amz-") {
			headers[name] = strings.Join(values, ",")
		}
	}
	names := slices.Sorted(maps.Keys(headers))
	var canonical strings.Builder
	for _, name := range names {
		canonical.WriteString(name + ":" + strings.Join(strings.Fields(headers[name]), " ") + "\n")
	}
	signed := strings.Join(names, ";")

	request := strings.Join([]string{req.Method, req.URL.EscapedPath(), canonicalQuery(req.URL.Query()), canonical.String(), signed, unsignedPayload}, "\n")
	scope := stamp[:8] + "/" + s.region + "/s3/aws4_request"
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+s.credentials.AccessKeyID+"/"+scope+", SignedHeaders="+signed+", Signature="+s.signature(stamp, scope, request))
}

// presign returns link with a signature in its query that lets anyone send
// method to it until lifetime has passed.
func (s signer) presign(method string, link *url.URL, now time.Time, lifetime time.Duration) string {
	stamp := now.UTC().Format("20060102T150405Z")
	scope := stamp[:8] + "/" + s.region + "/s3/aws4_request"

	query := link.Query()
	query.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	query.Set("X-Amz-Credential", s.credentials.AccessKeyID+"/"+scope)
	query.Set("X-Amz-Date", stamp)
	query.Set("X-Amz-Expires", strconv.Itoa(int(lifetime/time.Second)))
	query.Set("X-Amz-SignedHeaders", "host")
	if s.credentials.SessionToken != "" {
		query.Set("X-Amz-Security-Token", s.credentials.SessionToken)
	}

	canonical := canonicalQuery(query)
	request := strings.Join([]string{method, link.EscapedPath(), canonical, "host:" + link.Host + "\n", "host", unsignedPayload}, "\n")

	signed := *link
	signed.RawQuery = canonical + "&X-Amz-Signature=" + s.signature(stamp, scope, request)

	return signed.String()
}

func (s signer) signature(stamp, scope, request string) string {
	digest := sha256.Sum256([]byte(request))
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hex.EncodeToString(digest[:])

	key := hmacSHA256([]byte("AWS4"+s.credentials.SecretAccessKey), stamp[:8])
	for _, part := range []string{s.region, "s3", "aws4_request"} {
		key = hmacSHA256(key, part)
	}

	return hex.EncodeToString(hmacSHA256(key, toSign))
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))

	return mac.Sum(nil)
}

// canonicalQuery sorts the query by name and escapes it as SigV4 does.
func canonicalQuery(query url.Values) string {
	var pairs []string
	for _, name := range slices.Sorted(maps.Keys(query)) {
		for _, value := range slices.Sorted(slices.Values(query[name])) {
			pairs = append(pairs, awsEscape(name, false)+"="+awsEscape(value, false))
		}
	}

	return strings.Join(pairs, "&")
}

// awsEscape escapes every byte but the unreserved characters, as SigV4
// requires, keeping slashes when path is set.
func awsEscape(value string, path bool) string {
	var escaped strings.Builder
	for _, b := range []byte(value) {
		switch {
		case 'A' <= b && b <= 'Z', 'a' <= b && b <= 'z', '0' <= b && b <= '9', b == '-', b == '.', b == '_', b == '~', path && b == '/':
			escaped.WriteByte(b)
		default:
			escaped.WriteString("%" + strings.ToUpper(hex.EncodeToString([]byte{b})))
		}
	}

	return escaped.String()
}
