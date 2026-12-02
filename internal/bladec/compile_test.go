package bladec

import (
	"strings"
	"testing"
)

func compileTest(t *testing.T, src string) (*Result, error) {
	t.Helper()

	return Compile(src, Options{Name: "page", View: func(name string) bool { return name != "missing" }})
}

func TestCompileErrorsNameTheLine(t *testing.T) {
	tests := []struct {
		src  string
		line int
		want string
	}{
		{"<p>\n@if($a)\n<b>", 2, "@if is never closed"},
		{"<p>\n\n@endif", 3, "@endif has no opening directive"},
		{"@foreach($a as $b)\n@endif", 2, "@endif closes @foreach from line 1"},
		{"<p>\n@if($a\n", 2, "@if's ( is never closed"},
		{"<div>\n  <x-alert>\n", 2, "<x-alert> is never closed"},
		{"{{ $a", 1, "{{ is never closed with }}"},
		{"\n\n@while($a)", 3, "@while isn't supported"},
		{"\n{{ new Foo() }}", 2, `"new" isn't supported`},
		{"@include('missing')", 1, "there's no view named missing"},
		{"@if($a)\n@php($x = 1)\n@endif\n{{ $x }}", 4, "$x is set inside a block that ended on line 3"},
	}
	for _, test := range tests {
		_, err := compileTest(t, test.src)
		e, ok := err.(*Error)
		if !ok {
			t.Errorf("%q: got %v, want a compile error", test.src, err)
			continue
		}
		if e.Line != test.line || !strings.Contains(e.Message, test.want) {
			t.Errorf("%q: got line %d %q, want line %d containing %q", test.src, e.Line, e.Message, test.line, test.want)
		}
	}
}

func TestCompileKeepsTextThatIsNotBlade(t *testing.T) {
	src := "<style>@media (max-width: 600px) {}</style> mail@example.com @@if {{-- gone --}}@{{ raw }}"
	result, err := compileTest(t, src)
	if err != nil {
		t.Fatal(err)
	}
	want := `<style>@media (max-width: 600px) {}</style> mail@example.com @if {{"{{"}} raw }}`
	if result.Source != want {
		t.Errorf("got  %s\nwant %s", result.Source, want)
	}
}

func TestCompileMapsLinesBackToTheView(t *testing.T) {
	result, err := compileTest(t, "<ul>\n@foreach($items as $item)\n<li>{{ $item }}</li>\n@endforeach\n</ul>")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(result.Source, "\n")
	for i, line := range lines {
		if strings.Contains(line, "<li>") && result.Lines[i] != 3 {
			t.Errorf("the <li> line maps to line %d, want 3", result.Lines[i])
		}
	}
}
