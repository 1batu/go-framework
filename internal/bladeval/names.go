package bladeval

import (
	"strings"
	"unicode"
)

// ExportName returns the exported Go name for a PHP variable, property,
// method, or key: created_at is CreatedAt, isError is IsError, and id and
// avatar_url follow Go's initialisms as ID and AvatarURL.
func ExportName(name string) string {
	var b strings.Builder
	for _, word := range SplitWords(name) {
		upper := strings.ToUpper(word)
		if initialisms[upper] {
			b.WriteString(upper)
			continue
		}
		runes := []rune(word)
		runes[0] = unicode.ToUpper(runes[0])
		b.WriteString(string(runes))
	}

	return b.String()
}

// SplitWords splits snake_case, kebab-case, and camelCase names into words.
func SplitWords(name string) []string {
	var words []string
	var current []rune
	runes := []rune(name)
	for i, r := range runes {
		if r == '_' || r == '-' {
			if len(current) > 0 {
				words = append(words, string(current))
				current = nil
			}
			continue
		}
		if unicode.IsUpper(r) && len(current) > 0 {
			prevLower := unicode.IsLower(runes[i-1]) || unicode.IsDigit(runes[i-1])
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if prevLower || nextLower && unicode.IsUpper(runes[i-1]) {
				words = append(words, string(current))
				current = nil
			}
		}
		current = append(current, r)
	}
	if len(current) > 0 {
		words = append(words, string(current))
	}

	return words
}

// initialisms are the words that Go names write in capitals, as golint
// lists them.
var initialisms = map[string]bool{
	"ACL": true, "API": true, "ASCII": true, "CPU": true, "CSS": true, "DNS": true, "EOF": true, "GUID": true,
	"HTML": true, "HTTP": true, "HTTPS": true, "ID": true, "IP": true, "JSON": true, "LHS": true, "QPS": true,
	"RAM": true, "RHS": true, "RPC": true, "SLA": true, "SMTP": true, "SQL": true, "SSH": true, "TCP": true,
	"TLS": true, "TTL": true, "UDP": true, "UI": true, "UID": true, "UUID": true, "URI": true, "URL": true,
	"UTF8": true, "VM": true, "XML": true, "XMPP": true, "XSRF": true, "XSS": true,
}

// NormalizeName makes user-id, userId, and user_id the same name.
func NormalizeName(name string) string {
	return strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(name))
}

// ComponentViews returns the views an anonymous component's tag may name,
// in order: <x-card> is components.card, card.index, or card.card.
func ComponentViews(name string) []string {
	prefix, rest := "components.", name
	namespace, after, namespaced := strings.Cut(name, "::")
	if namespaced {
		prefix, rest = namespace+"::components.", after
	}
	views := []string{prefix + rest, prefix + rest + ".index", prefix + rest + "." + rest[strings.LastIndex(rest, ".")+1:]}
	if namespaced {
		views = append(views, namespace+"::"+rest)
	}

	return views
}
