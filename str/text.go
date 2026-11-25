package str

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// After returns what follows the first search, or all of s when it doesn't
// contain search: After("app/Http/Kernel", "/") is "Http/Kernel".
func After(s, search string) string {
	if search == "" {
		return s
	}
	if _, after, found := strings.Cut(s, search); found {
		return after
	}

	return s
}

// AfterLast returns what follows the last search, or all of s:
// AfterLast("app/Http/Kernel", "/") is "Kernel".
func AfterLast(s, search string) string {
	if search == "" {
		return s
	}
	if i := strings.LastIndex(s, search); i >= 0 {
		return s[i+len(search):]
	}

	return s
}

// Before returns what comes before the first search, or all of s:
// Before("app/Http/Kernel", "/") is "app".
func Before(s, search string) string {
	if search == "" {
		return s
	}
	before, _, _ := strings.Cut(s, search)

	return before
}

// BeforeLast returns what comes before the last search, or all of s:
// BeforeLast("app/Http/Kernel", "/") is "app/Http".
func BeforeLast(s, search string) string {
	if search == "" {
		return s
	}
	if i := strings.LastIndex(s, search); i >= 0 {
		return s[:i]
	}

	return s
}

// Between returns what's between the first from and the last to after it:
// Between("[a] and [b]", "[", "]") is "a] and [b". It skips a search that s
// doesn't contain, so Between("[a", "[", "]") is "a" and Between("a", "[",
// "]") is "a". Use [strings.Cut] when you need to know whether s holds them.
// It returns all of s when from or to is empty.
func Between(s, from, to string) string {
	if from == "" || to == "" {
		return s
	}

	return BeforeLast(After(s, from), to)
}

// BetweenFirst returns what's between the first from and the first to after
// it: BetweenFirst("[a] and [b]", "[", "]") is "a". Like [Between], it skips a
// search that s doesn't contain.
func BetweenFirst(s, from, to string) string {
	if from == "" || to == "" {
		return s
	}

	return Before(After(s, from), to)
}

// Take returns the first n characters of s: Take("Build something
// amazing!", 5) is "Build".
func Take(s string, n int) string {
	if n <= 0 {
		return ""
	}
	count := 0
	for i := range s {
		if count == n {
			return s[:i]
		}
		count++
	}

	return s
}

// Start returns s starting with a single prefix: Start("this/string", "/")
// and Start("//this/string", "/") are both "/this/string".
func Start(s, prefix string) string {
	if prefix == "" {
		return s
	}
	for strings.HasPrefix(s, prefix) {
		s = s[len(prefix):]
	}

	return prefix + s
}

// Finish returns s ending with a single cap: Finish("this/string", "/") and
// Finish("this/string//", "/") are both "this/string/".
func Finish(s, cap string) string {
	if cap == "" {
		return s
	}
	for strings.HasSuffix(s, cap) {
		s = s[:len(s)-len(cap)]
	}

	return s + cap
}

// ReplaceLast replaces the last search in s: ReplaceLast("the fox the dog",
// "the", "a") is "the fox a dog".
func ReplaceLast(s, search, replace string) string {
	i := strings.LastIndex(s, search)
	if search == "" || i < 0 {
		return s
	}

	return s[:i] + replace + s[i+len(search):]
}

// ReplaceStart replaces search only where s starts with it:
// ReplaceStart("Hello World", "Hello", "Laravel") is "Laravel World".
func ReplaceStart(s, search, replace string) string {
	if rest, found := strings.CutPrefix(s, search); search != "" && found {
		return replace + rest
	}

	return s
}

// ReplaceEnd replaces search only where s ends with it:
// ReplaceEnd("Hello World", "World", "Laravel") is "Hello Laravel".
func ReplaceEnd(s, search, replace string) string {
	if rest, found := strings.CutSuffix(s, search); search != "" && found {
		return rest + replace
	}

	return s
}

// Swap replaces each key of replacements with its value in one pass, trying
// longer keys first, so a replacement is never replaced again:
//
//	str.Swap("Tacos are great!", map[string]string{
//		"Tacos": "Burritos",
//		"great": "fantastic",
//	}) // Burritos are fantastic!
func Swap(s string, replacements map[string]string) string {
	keys := slices.SortedFunc(maps.Keys(replacements), func(a, b string) int {
		return cmp.Or(cmp.Compare(len(b), len(a)), cmp.Compare(a, b))
	})
	var pairs []string
	for _, key := range keys {
		if key != "" {
			pairs = append(pairs, key, replacements[key])
		}
	}

	return strings.NewReplacer(pairs...).Replace(s)
}

// Resembles reports whether s matches pattern, in which * stands for any
// characters, none included: Resembles("posts/1/edit", "posts/*") is true.
// Matching is case-sensitive.
func Resembles(s, pattern string) bool {
	text, wild := []rune(s), []rune(pattern)
	p, t := 0, 0
	star, starText := -1, 0
	for t < len(text) {
		switch {
		case p < len(wild) && wild[p] == '*':
			star, starText = p, t
			p++
		case p < len(wild) && wild[p] == text[t]:
			p++
			t++
		case star >= 0:
			starText++
			p, t = star+1, starText
		default:
			return false
		}
	}
	for p < len(wild) && wild[p] == '*' {
		p++
	}

	return p == len(wild)
}

// LimitWith shortens text to at most n characters, as Limit does, and ends
// text it cut with end: LimitWith("The quick brown fox", 9, " →") is
// "The quick →".
func LimitWith(s string, n int, end string) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}

	return strings.TrimRightFunc(string(runes[:max(n, 0)]), unicode.IsSpace) + end
}

// WordsWith shortens text to at most n words, as Words does, and ends text
// it cut with end. White space between the words it keeps stays as it is.
func WordsWith(s string, n int, end string) string {
	seen, inWord := 0, false
	for i, r := range s {
		if unicode.IsSpace(r) {
			inWord = false
			continue
		}
		if !inWord {
			if seen == n {
				return strings.TrimRightFunc(s[:i], unicode.IsSpace) + end
			}
			seen++
			inWord = true
		}
	}

	return s
}

// WordCount returns the number of words in s, separated by white space.
func WordCount(s string) int {
	count := 0
	for range strings.FieldsSeq(s) {
		count++
	}

	return count
}

// Excerpt returns the text around the first match of phrase, ignoring case,
// with up to radius characters on each side and "..." where it cut text:
// Excerpt("This is my name", "my", 3) is "...is my na...". It reports false
// when s doesn't contain phrase.
func Excerpt(s, phrase string, radius int) (string, bool) {
	start, end, found := indexFold(s, phrase)
	if !found {
		return "", false
	}
	radius = max(radius, 0)

	before := []rune(strings.TrimLeftFunc(s[:start], unicode.IsSpace))
	kept := strings.TrimLeftFunc(string(before[max(len(before)-radius, 0):]), unicode.IsSpace)
	if radius == 0 {
		kept = ""
	}
	if kept != string(before) {
		kept = "..." + kept
	}

	after := []rune(strings.TrimRightFunc(s[end:], unicode.IsSpace))
	tail := strings.TrimRightFunc(string(after[:min(radius, len(after))]), unicode.IsSpace)
	if tail != string(after) {
		tail += "..."
	}

	return kept + s[start:end] + tail, true
}

// indexFold returns where phrase first appears in s, ignoring case.
func indexFold(s, phrase string) (start, end int, found bool) {
	length := utf8.RuneCountInString(phrase)
	for start = range len(s) + 1 {
		if start < len(s) && !utf8.RuneStart(s[start]) {
			continue
		}
		end = start
		for range length {
			if end == len(s) {
				break
			}
			_, size := utf8.DecodeRuneInString(s[end:])
			end += size
		}
		if strings.EqualFold(s[start:end], phrase) {
			return start, end, true
		}
	}

	return 0, 0, false
}

// WordWrap breaks lines at spaces so each is at most width characters,
// where its words allow. A longer word keeps a line of its own:
// WordWrap("The quick brown fox", 10) is "The quick\nbrown fox".
func WordWrap(s string, width int) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		var wrapped strings.Builder
		length := 0
		for j, word := range strings.Split(line, " ") {
			wordLength := utf8.RuneCountInString(word)
			if j > 0 {
				if length+1+wordLength > width {
					wrapped.WriteByte('\n')
					length = 0
				} else {
					wrapped.WriteByte(' ')
					length++
				}
			}
			wrapped.WriteString(word)
			length += wordLength
		}
		lines[i] = wrapped.String()
	}

	return strings.Join(lines, "\n")
}

// PadStart pads s at the start with pad to width characters:
// PadStart("42", 5, '0') is "00042".
func PadStart(s string, width int, pad rune) string {
	return strings.Repeat(string(pad), missing(s, width)) + s
}

// PadEnd pads s at the end with pad to width characters:
// PadEnd("Alien", 8, '-') is "Alien---".
func PadEnd(s string, width int, pad rune) string {
	return s + strings.Repeat(string(pad), missing(s, width))
}

// PadBoth pads s on both sides with pad to width characters, with the extra
// one at the end: PadBoth("James", 10, '_') is "__James___".
func PadBoth(s string, width int, pad rune) string {
	n := missing(s, width)

	return strings.Repeat(string(pad), n/2) + s + strings.Repeat(string(pad), n-n/2)
}

// missing returns how many characters s lacks to be width long.
func missing(s string, width int) int {
	return max(width-utf8.RuneCountInString(s), 0)
}

// Mask replaces characters of s with mask, from index to the end, or for
// length characters when given. A negative index counts back from the end,
// and a negative length leaves that many characters at the end:
//
//	str.Mask("taylor@example.com", '*', 3)     // tay***************
//	str.Mask("taylor@example.com", '*', -11, 3) // taylor@***mple.com
//	str.Mask("4242424242424242", '*', 0, -4)   // ************4242
func Mask(s string, mask rune, index int, length ...int) string {
	runes := []rune(s)
	start := index
	if start < 0 {
		start = max(len(runes)+start, 0)
	}
	end := len(runes)
	if len(length) > 0 && length[0] >= 0 {
		end = start + length[0]
	} else if len(length) > 0 {
		end = len(runes) + length[0]
	}

	for i := start; i < min(end, len(runes)); i++ {
		runes[i] = mask
	}

	return string(runes)
}

// Deduplicate replaces each run of r in s with a single r:
// Deduplicate("The   Laravel   Framework", ' ') is "The Laravel Framework".
func Deduplicate(s string, r rune) string {
	var b strings.Builder
	afterR := false
	for _, c := range s {
		if c != r || !afterR {
			b.WriteRune(c)
		}
		afterR = c == r
	}

	return b.String()
}

// Digits returns only the ASCII digits of s: Digits("(555) 123-4567") is
// "5551234567".
func Digits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}

		return -1
	}, s)
}
