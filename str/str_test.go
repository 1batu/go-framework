package str_test

import (
	"testing"

	"github.com/laravel/go-framework/str"
)

func TestStrings(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"Title", str.Title("a nice title"), "A Nice Title"},
		{"Title keeps apostrophes inside words", str.Title("don't stop me now"), "Don't Stop Me Now"},
		{"UpperFirst", str.UpperFirst("élan vital"), "Élan vital"},
		{"Headline from studly case", str.Headline("EmailNotificationSent"), "Email Notification Sent"},
		{"Headline from snake case", str.Headline("first_name"), "First Name"},
		{"Snake keeps capitals in a row together", str.Snake("UserID"), "user_id"},
		{"Snake splits an acronym from the next word", str.Snake("HTTPServer"), "http_server"},
		{"Snake from words", str.Snake("create posts-table"), "create_posts_table"},
		{"Kebab", str.Kebab("BlogPost"), "blog-post"},
		{"Studly", str.Studly("blog_post"), "BlogPost"},
		{"Camel", str.Camel("create_posts_table"), "createPostsTable"},
		{"Slug", str.Slug("  Hello   World!  "), "hello-world"},
		{"Slug keeps accents", str.Slug("Café au lait"), "café-au-lait"},
		{"Limit cuts at characters", str.Limit("The quick brown fox", 9), "The quick..."},
		{"Limit counts characters, not bytes", str.Limit("这是一段中文", 2), "这是..."},
		{"Limit leaves short text", str.Limit("Short.", 9), "Short."},
		{"Words", str.Words("Perfectly balanced, as all things should be.", 3), "Perfectly balanced, as..."},
		{"Squish", str.Squish("  laravel    framework  "), "laravel framework"},
	}
	for _, test := range tests {
		if test.got != test.want {
			t.Errorf("%s: got %q, want %q", test.name, test.got, test.want)
		}
	}
}

func TestPlurals(t *testing.T) {
	plurals := map[string]string{
		"post":        "posts",
		"category":    "categories",
		"day":         "days",
		"box":         "boxes",
		"status":      "statuses",
		"analysis":    "analyses",
		"child":       "children",
		"Person":      "People",
		"salesperson": "salespeople",
		"human":       "humans",
		"news":        "news",
		"BlogPost":    "BlogPosts",
		"blog_post":   "blog_posts",
	}
	for word, plural := range plurals {
		if got := str.Plural(word); got != plural {
			t.Errorf("Plural(%q) = %q, want %q", word, got, plural)
		}
		if got := str.Singular(plural); got != word {
			t.Errorf("Singular(%q) = %q, want %q", plural, got, word)
		}
	}

	for _, singular := range []string{"house", "bus", "mouse", "series", "address"} {
		if got := str.Singular(str.Plural(singular)); got != singular {
			t.Errorf("Singular(Plural(%q)) = %q", singular, got)
		}
	}
}

func TestPluralWithACount(t *testing.T) {
	for count, want := range map[int]string{0: "comments", 1: "comment", 2: "comments", -1: "comment"} {
		if got := str.Plural("comment", count); got != want {
			t.Errorf("Plural(comment, %d) = %q, want %q", count, got, want)
		}
	}
}
