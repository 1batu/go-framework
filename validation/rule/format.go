package rule

import (
	"encoding/base64"
	"encoding/json/jsontext"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"uuid"

	"github.com/laravel/go-framework/validation"
)

var (
	// Email passes an email address, such as taylor@example.com.
	Email validation.Rule = check{name: "email", passes: func(f validation.Field) bool {
		text := f.String()
		address, err := mail.ParseAddress(text)
		return err == nil && address.Address == text
	}}
	// URL passes an http or https URL with a host.
	URL validation.Rule = URLSchemes("http", "https")
	// UUID passes a UUID in its hyphenated form.
	UUID validation.Rule = check{name: "uuid", passes: func(f validation.Field) bool {
		_, ok := parseUUID(f.String())
		return ok
	}}
	// ULID passes a ULID, such as 01ARZ3NDEKTSV4RRFFQ69G5FAV.
	ULID validation.Rule = matching("ulid", regexp.MustCompile(`^[0-7][0-9A-HJKMNP-TV-Za-hjkmnp-tv-z]{25}$`))
	// IP passes an IPv4 or IPv6 address.
	IP validation.Rule = ip("ip", func(netip.Addr) bool { return true })
	// IPv4 passes an IPv4 address.
	IPv4 validation.Rule = ip("ipv4", netip.Addr.Is4)
	// IPv6 passes an IPv6 address.
	IPv6 validation.Rule = ip("ipv6", netip.Addr.Is6)
	// MACAddress passes a MAC address, such as 00:1A:2B:3C:4D:5E.
	MACAddress validation.Rule = check{name: "mac_address", passes: func(f validation.Field) bool {
		address, err := net.ParseMAC(f.String())
		return err == nil && len(address) == 6
	}}
	// HexColor passes a color such as #1e90ff or #fff.
	HexColor validation.Rule = matching("hex_color", regexp.MustCompile(`(?i)^#(?:(?:[0-9a-f]{3}){1,2}|(?:[0-9a-f]{4}){1,2})$`))
	// JSON passes text that holds JSON.
	JSON validation.Rule = check{name: "json", passes: func(f validation.Field) bool {
		text, ok := f.Value.(string)
		return ok && jsontext.Value(text).IsValid()
	}}
	// Base64 passes padded Base64 text.
	Base64 validation.Rule = check{name: "base64", passes: func(f validation.Field) bool {
		text, ok := f.Value.(string)
		_, err := base64.StdEncoding.Strict().DecodeString(text)
		return ok && err == nil
	}}
)

// URLSchemes passes a URL with a host and one of the schemes, such as
// URLSchemes("https", "wss").
func URLSchemes(schemes ...string) validation.Rule {
	return check{name: "url", passes: func(f validation.Field) bool {
		link, err := url.Parse(f.String())
		return err == nil && link.Host != "" && slices.ContainsFunc(schemes, func(scheme string) bool {
			return strings.EqualFold(scheme, link.Scheme)
		})
	}}
}

// UUIDVersion passes a UUID of the given version, such as 7.
func UUIDVersion(version int) validation.Rule {
	return check{name: "uuid", passes: func(f validation.Field) bool {
		id, ok := parseUUID(f.String())
		return ok && int(id[6]>>4) == version
	}}
}

// Regex passes text that matches the pattern. Go's patterns have no
// lookarounds or backreferences. Regex panics when the pattern doesn't
// compile.
func Regex(pattern string) validation.Rule {
	compiled := regexp.MustCompile(pattern)

	return check{name: "regex", passes: func(f validation.Field) bool {
		text, ok := textOf(f)
		return ok && compiled.MatchString(text)
	}}
}

// NotRegex passes text that doesn't match the pattern. NotRegex panics when
// the pattern doesn't compile.
func NotRegex(pattern string) validation.Rule {
	compiled := regexp.MustCompile(pattern)

	return check{name: "not_regex", passes: func(f validation.Field) bool {
		text, ok := textOf(f)
		return ok && !compiled.MatchString(text)
	}}
}

func parseUUID(text string) (uuid.UUID, bool) {
	if len(text) != 36 {
		return uuid.UUID{}, false
	}
	id, err := uuid.Parse(text)

	return id, err == nil
}

func ip(name string, version func(netip.Addr) bool) validation.Rule {
	return check{name: name, passes: func(f validation.Field) bool {
		address, err := netip.ParseAddr(f.String())
		return err == nil && address.Zone() == "" && version(address)
	}}
}
