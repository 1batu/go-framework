package bladec

import (
	"strings"
	"testing"
)

// testScope declares $user and $loop as template variables, and exposes
// the Status class.
type testScope struct{}

func (testScope) variable(name string, safe bool) (string, error) {
	if name == "user" || name == "loop" {
		return "$" + name, nil
	}
	if safe {
		return call("bladeGet", "$", quote(exportName(name))), nil
	}

	return "$." + exportName(name), nil
}

func (testScope) class(name string) (string, error) {
	if name == "Status" {
		return "OrderStatus", nil
	}

	return "", errUnknownClass
}

func (testScope) hasFunc(name string) bool { return name == "money" }

var errUnknownClass = &Error{Message: "unknown class"}

func TestCompileExpr(t *testing.T) {
	tests := []struct{ php, want string }{
		{`$title`, `$.Title`},
		{`$created_at`, `$.CreatedAt`},
		{`$user->id`, `$user.ID`},
		{`$user->avatar_url`, `$user.AvatarURL`},
		{`$post->author->name`, `$.Post.Author.Name`},
		{`$user?->name`, `(bladeGet $user "Name")`},
		{`$user->can('edit', $post)`, `(bladeCall $user "Can" "edit" $.Post)`},
		{`$items['sku']`, `(bladeIndex $.Items "sku")`},
		{`$items[0]`, `(bladeIndex $.Items 0)`},
		{`count($users)`, `(bladeCount $.Users)`},
		{`'Hi ' . $name . '!'`, `(bladeConcat "Hi " $.Name "!")`},
		{`"Hi {$user->name}, $title"`, `(bladeConcat "Hi " $user.Name ", " $.Title)`},
		{`$a > 1 && ! $b`, `(and (bladeGt $.A 1) (not (bladeTruthy $.B)))`},
		{`$a === null || $b != 2`, `(or (bladeSame $.A nil) (not (bladeEq $.B 2)))`},
		{`$name ?? 'Anon'`, `(bladeCoalesce (bladeGet $ "Name") "Anon")`},
		{`$user->bio ?? 'none'`, `(bladeCoalesce (bladeGet $user "Bio") "none")`},
		{`$ok ? $user->name : 'guest'`, `(bladeTernary $.Ok (bladeGet $user "Name") "guest")`},
		{`$name ?: 'x'`, `(bladeElvis $.Name "x")`},
		{`$a + $b * 2`, `(bladeAdd $.A (bladeMul $.B 2))`},
		{`-$a`, `(bladeNeg $.A)`},
		{`(int) $count`, `(bladeCast "int" $.Count)`},
		{`['a', 'b']`, `(list "a" "b")`},
		{`['p-4', 'bg-red' => $error]`, `(bladeArray 0 "p-4" "bg-red" $.Error)`},
		{`Status::Shipped`, `(bladeStatic "OrderStatus" "Shipped")`},
		{`money($total)`, `(money $.Total)`},
		{`route('posts.show', ['post' => $post->id])`, `(route "posts.show" "post" $.Post.ID)`},
		{`isset($user->bio)`, `(bladeIsset (bladeGet $user "Bio"))`},
		{`$isError()`, `(bladeCall $ "IsError")`},
		{`true`, `true`},
		{`null`, `nil`},
	}
	for _, test := range tests {
		got, err := compileExpr(test.php, testScope{})
		if err != nil {
			t.Errorf("%s: %v", test.php, err)
			continue
		}
		if got != test.want {
			t.Errorf("%s\n got: %s\nwant: %s", test.php, got, test.want)
		}
	}
}

func TestCompileExprRejectsUnsupportedSyntax(t *testing.T) {
	tests := map[string]string{
		`new Foo()`:     `"new" isn't supported`,
		`fn($x) => $x`:  `"fn" isn't supported`,
		`unknown($x)`:   `unknown function unknown`,
		`Nope::X`:       `unknown class`,
		`$a = 1`:        `unexpected "="`,
		`__('Welcome')`: `no translations`,
		`foo(name: 1)`:  `named arguments`,
	}
	for php, want := range tests {
		_, err := compileExpr(php, testScope{})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want an error containing %q", php, err, want)
		}
	}
}
