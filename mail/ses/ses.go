// Package ses sends email through Amazon SES's v2 API, signing each
// request with AWS Signature Version 4.
package ses

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/laravel/go-framework/mail"
)

// Transport sends email through Amazon SES.
type Transport struct {
	// Region is the AWS region, such as us-east-1.
	Region string
	// AccessKeyID, SecretAccessKey, and SessionToken are the credentials
	// that sign each request. SessionToken is only for temporary
	// credentials.
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
	// ConfigurationSet is the configuration set every email sends with.
	// Empty means none.
	ConfigurationSet string
	// Endpoint replaces the region's endpoint, such as for a local SES
	// emulator. Empty means https://email.<region>.amazonaws.com.
	Endpoint string
	// Client sends the requests. Nil means a client with a 30 second
	// timeout.
	Client *http.Client
}

var defaultClient = &http.Client{Timeout: 30 * time.Second}

type destination struct {
	ToAddresses  []string `json:",omitempty"`
	CcAddresses  []string `json:",omitempty"`
	BccAddresses []string `json:",omitempty"`
}

type tag struct {
	Name  string
	Value string
}

type request struct {
	FromEmailAddress string
	Destination      destination
	Content          struct {
		Raw struct {
			Data []byte
		}
	}
	EmailTags            []tag  `json:",omitempty"`
	ConfigurationSetName string `json:",omitempty"`
}

// Send sends the email as a raw MIME message.
func (t *Transport) Send(ctx context.Context, email *mail.Email) error {
	if t.AccessKeyID == "" || t.SecretAccessKey == "" {
		return errors.New("ses: the mailer has no AWS credentials: set AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY")
	}
	if email.HTML == "" && email.Text == "" {
		return errors.New("ses: SES needs an HTML or text body")
	}
	raw, err := email.MIME(ctx)
	if err != nil {
		return err
	}

	body := request{
		FromEmailAddress: email.From.Email,
		Destination: destination{
			ToAddresses:  emails(email.To),
			CcAddresses:  emails(email.CC),
			BccAddresses: emails(email.BCC),
		},
		ConfigurationSetName: t.ConfigurationSet,
	}
	body.Content.Raw.Data = raw
	for _, name := range slices.Sorted(maps.Keys(email.Tags)) {
		body.EmailTags = append(body.EmailTags, tag{Name: name, Value: email.Tags[name]})
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}

	endpoint := strings.TrimRight(cmp.Or(t.Endpoint, "https://email."+t.Region+".amazonaws.com"), "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/v2/email/outbound-emails", bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	sign(req, data, t.AccessKeyID, t.SecretAccessKey, t.SessionToken, t.Region, "ses", time.Now())

	res, err := cmp.Or(t.Client, defaultClient).Do(req)
	if err != nil {
		return fmt.Errorf("ses: couldn't send the email: %w", err)
	}
	defer res.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode < 200 || res.StatusCode > 299 {
		var rejection struct {
			Message string `json:"message"`
		}
		message := strings.TrimSpace(string(answer))
		if json.Unmarshal(answer, &rejection) == nil && rejection.Message != "" {
			message = rejection.Message
		}

		return fmt.Errorf("ses: SES rejected the email with HTTP %d: %s", res.StatusCode, message)
	}

	return nil
}

func emails(addresses []mail.Address) []string {
	list := make([]string, len(addresses))
	for i, address := range addresses {
		list[i] = address.Email
	}

	return list
}

// sign adds AWS Signature Version 4 headers to req, whose body is body.
func sign(req *http.Request, body []byte, keyID, secret, token, region, service string, now time.Time) {
	stamp := now.UTC().Format("20060102T150405Z")
	day := stamp[:8]
	req.Header.Set("X-Amz-Date", stamp)
	if token != "" {
		req.Header.Set("X-Amz-Security-Token", token)
	}

	headers := map[string]string{"host": req.URL.Host}
	for name, values := range req.Header {
		headers[strings.ToLower(name)] = strings.Join(values, ",")
	}
	names := slices.Sorted(maps.Keys(headers))
	var canonicalHeaders strings.Builder
	for _, name := range names {
		canonicalHeaders.WriteString(name + ":" + strings.TrimSpace(headers[name]) + "\n")
	}
	signed := strings.Join(names, ";")

	query := req.URL.Query()
	var pairs []string
	for _, key := range slices.Sorted(maps.Keys(query)) {
		for _, value := range slices.Sorted(slices.Values(query[key])) {
			pairs = append(pairs, escape(key)+"="+escape(value))
		}
	}

	canonical := strings.Join([]string{
		req.Method,
		cmp.Or(req.URL.EscapedPath(), "/"),
		strings.Join(pairs, "&"),
		canonicalHeaders.String(),
		signed,
		hexHash(body),
	}, "\n")
	scope := day + "/" + region + "/" + service + "/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hexHash([]byte(canonical))

	key := hmacSHA256([]byte("AWS4"+secret), day)
	for _, part := range []string{region, service, "aws4_request"} {
		key = hmacSHA256(key, part)
	}
	signature := hex.EncodeToString(hmacSHA256(key, toSign))

	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+keyID+"/"+scope+", SignedHeaders="+signed+", Signature="+signature)
}

func escape(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

func hexHash(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))

	return mac.Sum(nil)
}
