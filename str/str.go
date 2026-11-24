// Package str reshapes text for display and for names: a post's title
// becomes its slug, a column becomes a heading, and a long comment becomes
// a one-line preview.
//
//	str.Slug("My First Post")              // my-first-post
//	str.Headline("first_name")             // First Name
//	str.Limit("The quick brown fox", 9)    // The quick...
//	str.Plural("comment", len(comments))   // comment, or comments
//	str.AfterLast("app/Http/Kernel", "/")  // Kernel
//	str.Mask("taylor@example.com", '*', 3) // tay***************
//
// It also makes random strings and identifiers: str.Random for tokens,
// str.Password, and str.UUID, str.UUID7, and str.ULID for keys.
//
// For upper and lower case, use the standard library's strings.ToUpper and
// strings.ToLower, and to remove a prefix or a suffix once,
// strings.TrimPrefix and strings.TrimSuffix. Lengths, positions, and widths
// count characters, not bytes.
package str

import (
	"slices"
	"strings"
	"unicode"
)

// Title capitalizes the first letter of each word: "a nice title" is
// "A Nice Title". It replaces the standard library's deprecated
// strings.Title.
func Title(s string) string {
	runes := []rune(s)
	for i, r := range runes {
		if i == 0 || !isWordRune(runes[i-1]) && runes[i-1] != '\'' && runes[i-1] != '’' {
			runes[i] = unicode.ToTitle(r)
		}
	}

	return string(runes)
}

// UpperFirst capitalizes the first letter: "taylor otwell" is
// "Taylor otwell".
func UpperFirst(s string) string {
	for i, r := range s {
		if i == 0 {
			return string(unicode.ToTitle(r)) + s[len(string(r)):]
		}
	}

	return s
}

// Headline turns a name in any case into words for a heading:
// "EmailNotificationSent" and "email_notification_sent" are both
// "Email Notification Sent".
func Headline(s string) string {
	words := split(s)
	for i, word := range words {
		words[i] = UpperFirst(strings.ToLower(word))
	}

	return strings.Join(words, " ")
}

// Snake returns a name in snake case: "BlogPost" is "blog_post".
func Snake(s string) string {
	return joinLower(split(s), "_")
}

// Kebab returns a name in kebab case: "BlogPost" is "blog-post".
func Kebab(s string) string {
	return joinLower(split(s), "-")
}

// Studly returns a name in studly case, as a Go type's name:
// "blog_post" is "BlogPost".
func Studly(s string) string {
	var b strings.Builder
	for _, word := range split(s) {
		b.WriteString(UpperFirst(strings.ToLower(word)))
	}

	return b.String()
}

// Camel returns a name in camel case: "blog_post" is "blogPost".
func Camel(s string) string {
	studly := []rune(Studly(s))
	if len(studly) > 0 {
		studly[0] = unicode.ToLower(studly[0])
	}

	return string(studly)
}

// LowerFirst lowers the case of the first letter: "Taylor" is "taylor".
func LowerFirst(s string) string {
	for i, r := range s {
		if i == 0 {
			return string(unicode.ToLower(r)) + s[len(string(r)):]
		}
	}

	return s
}

// SplitUpper splits s before each capital letter: "laravelFramework" is
// "laravel" and "Framework", and "LaravelPHP" is "Laravel", "P", "H", and "P".
func SplitUpper(s string) []string {
	var pieces []string
	start := 0
	for i, r := range s {
		if unicode.IsUpper(r) && i > start {
			pieces = append(pieces, s[start:i])
			start = i
		}
	}
	if start < len(s) {
		pieces = append(pieces, s[start:])
	}

	return pieces
}

// Slug returns text as a URL slug: "Hello World!" is "hello-world".
// Accented letters stay, so "Café" is "café". For a slug of ASCII letters
// only, pass the text through ASCII first.
func Slug(s string) string {
	return SlugWith(s, "-")
}

// SlugWith returns text as a slug with words joined by separator:
// SlugWith("Hello World", "_") is "hello_world".
func SlugWith(s, separator string) string {
	var words []string
	for word := range strings.FieldsFuncSeq(s, func(r rune) bool { return !isWordRune(r) }) {
		words = append(words, strings.ToLower(word))
	}

	return strings.Join(words, separator)
}

// Limit shortens text to at most n characters, and ends text it cut with
// "...": Limit("The quick brown fox", 9) is "The quick...".
func Limit(s string, n int) string {
	return LimitWith(s, n, "...")
}

// Words shortens text to at most n words, and ends text it cut with "...":
// Words("Perfectly balanced, as all things should be.", 3) is
// "Perfectly balanced, as...".
func Words(s string, n int) string {
	return WordsWith(s, n, "...")
}

// Squish trims text and collapses each run of white space inside it to one
// space: "  laravel    framework  " is "laravel framework".
func Squish(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// Plural returns an English word's plural: "category" is "categories" and
// "child" is "children". Given a count, it returns the word as the count
// needs it, so a page may write:
//
//	{ len(comments) } { str.Plural("comment", len(comments)) }
//
// The last word of a name is made plural, so "BlogPost" is "BlogPosts".
func Plural(word string, count ...int) string {
	if len(count) > 0 && (count[0] == 1 || count[0] == -1) {
		return word
	}

	return inflect(word, pluralOf)
}

// Singular returns an English word's singular: "people" is "person" and
// "blog_posts" is "blog_post".
func Singular(word string) string {
	return inflect(word, singularOf)
}

// inflect changes the last word of a name, and keeps its case.
func inflect(name string, change func(word string) string) string {
	words := split(name)
	if len(words) == 0 {
		return name
	}
	last := words[len(words)-1]
	i := strings.LastIndex(name, last)
	changed := change(strings.ToLower(last))

	return name[:i] + matchCase(changed, last) + name[i+len(last):]
}

var irregular = [][2]string{
	{"person", "people"}, {"child", "children"}, {"man", "men"}, {"woman", "women"},
	{"mouse", "mice"}, {"foot", "feet"}, {"tooth", "teeth"}, {"goose", "geese"},
	{"status", "statuses"}, {"alias", "aliases"}, {"bus", "buses"},
}

var uncountable = []string{"data", "equipment", "fish", "information", "media", "metadata", "news", "series", "sheep", "species", "staff"}

func pluralOf(word string) string {
	if slices.Contains(uncountable, word) {
		return word
	}
	for _, pair := range irregular {
		if word == pair[0] || len(pair[0]) > 3 && strings.HasSuffix(word, pair[0]) {
			return strings.TrimSuffix(word, pair[0]) + pair[1]
		}
	}

	switch {
	case strings.HasSuffix(word, "sis"):
		return strings.TrimSuffix(word, "is") + "es"
	case strings.HasSuffix(word, "y") && len(word) > 1 && !strings.ContainsRune("aeiou", rune(word[len(word)-2])):
		return strings.TrimSuffix(word, "y") + "ies"
	case strings.HasSuffix(word, "s"), strings.HasSuffix(word, "x"), strings.HasSuffix(word, "z"),
		strings.HasSuffix(word, "ch"), strings.HasSuffix(word, "sh"):
		return word + "es"
	}

	return word + "s"
}

func singularOf(word string) string {
	if slices.Contains(uncountable, word) {
		return word
	}
	for _, pair := range irregular {
		if word == pair[1] || len(pair[1]) > 3 && strings.HasSuffix(word, pair[1]) {
			return strings.TrimSuffix(word, pair[1]) + pair[0]
		}
	}
	for _, rule := range [][2]string{
		{"ies", "y"}, {"yses", "ysis"}, {"sses", "ss"}, {"ches", "ch"}, {"shes", "sh"}, {"xes", "x"}, {"ss", "ss"}, {"us", "us"}, {"is", "is"}, {"s", ""},
	} {
		if stem, ok := strings.CutSuffix(word, rule[0]); ok && stem != "" {
			return stem + rule[1]
		}
	}

	return word
}

// matchCase gives word the case of like: all capitals, a capital first, or
// lower case.
func matchCase(word, like string) string {
	switch {
	case like == strings.ToUpper(like) && len(like) > 1:
		return strings.ToUpper(word)
	case unicode.IsUpper([]rune(like)[0]):
		return UpperFirst(word)
	}

	return word
}

// split breaks a name into its words, at spaces, underscores, dashes, and
// where a capital starts a word: "BlogPost", "blog_post", and "blog post"
// are all "blog" and "post". Capitals in a row stay together, so "UserID"
// is "User" and "ID".
func split(s string) []string {
	var words []string
	var word []rune
	runes := []rune(s)
	for i, r := range runes {
		if !isWordRune(r) {
			words, word = flush(words, word), nil
			continue
		}
		startsWord := unicode.IsUpper(r) && i > 0 && len(word) > 0 &&
			(unicode.IsLower(runes[i-1]) || unicode.IsDigit(runes[i-1]) || i+1 < len(runes) && unicode.IsLower(runes[i+1]))
		if startsWord {
			words, word = flush(words, word), nil
		}
		word = append(word, r)
	}

	return flush(words, word)
}

func flush(words []string, word []rune) []string {
	if len(word) == 0 {
		return words
	}

	return append(words, string(word))
}

func joinLower(words []string, separator string) string {
	for i, word := range words {
		words[i] = strings.ToLower(word)
	}

	return strings.Join(words, separator)
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}
