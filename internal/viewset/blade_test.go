package viewset_test

import (
	"bytes"
	"context"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"go.laravel.com/blade"
	"go.laravel.com/internal/viewset"
	"go.laravel.com/view"
)

// views returns a view set of Blade files, by path under resources/views.
func views(t *testing.T, files map[string]string, extensions ...blade.Extension) *viewset.Set {
	t.Helper()
	set, err := newViews(files, extensions...)
	if err != nil {
		t.Fatal(err)
	}

	return set
}

func newViews(files map[string]string, extensions ...blade.Extension) (*viewset.Set, error) {
	fsys := fstest.MapFS{}
	for path, text := range files {
		fsys[path] = &fstest.MapFile{Data: []byte(text)}
	}

	return viewset.New(viewset.Options{App: fsys, Helpers: view.Funcs, Blade: blade.Registry(extensions...)})
}

var spaces = regexp.MustCompile(`\s+`)

// render renders the view and collapses its whitespace.
func render(t *testing.T, set *viewset.Set, name string, data any, fragments ...string) string {
	t.Helper()
	var html bytes.Buffer
	if err := set.Render(context.Background(), &html, name, data, fragments...); err != nil {
		t.Fatal(err)
	}

	return strings.TrimSpace(spaces.ReplaceAllString(html.String(), " "))
}

func renderErr(set *viewset.Set, name string, data any) error {
	var html bytes.Buffer

	return set.Render(context.Background(), &html, name, data)
}

type page struct {
	Title string
	Body  string
	Items []string
	User  *person
}

type person struct {
	Name string
	ID   int
}

func (p *person) Greet(greeting string) string { return greeting + ", " + p.Name }

func TestBladeRendersEchoesAndConditionals(t *testing.T) {
	set := views(t, map[string]string{
		"page.blade.html": `
<h1>{{ $title }}</h1>
<p>{{ $body }}</p>
<div>{!! $body !!}</div>
{{-- hidden --}}
@{{ literal }}
@if ($user)
	{{ $user->greet('Hi') }} #{{ $user->id }}
@elseif (count($items) > 1)
	many
@else
	guest
@endif
@unless (empty($items)) has items @endunless
@isset($user->name) named @endisset
{{ $user?->name ?? 'anonymous' }}
`,
	})
	got := render(t, set, "page", page{Title: "Hello", Body: "<b>bold</b>", User: &person{Name: "Taylor", ID: 7}, Items: []string{"a"}})
	want := `<h1>Hello</h1> <p>&lt;b&gt;bold&lt;/b&gt;</p> <div><b>bold</b></div> {{ literal }} Hi, Taylor #7 has items named Taylor`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	got = render(t, set, "page", page{Title: "Hello", Items: []string{"a", "b"}})
	if !strings.Contains(got, "many") || !strings.Contains(got, "anonymous") {
		t.Errorf("got %s", got)
	}
}

func TestBladeLoops(t *testing.T) {
	set := views(t, map[string]string{
		"list.blade.html": `
@foreach ($items as $i => $item)
	@continue($item === 'skip')
	{{ $loop->iteration }}/{{ $loop->count }}:{{ $i }}={{ $item }}@if($loop->last)!@endif
	@foreach (['x'] as $inner){{ $loop->depth }}{{ $loop->parent->index }}@endforeach
@endforeach
@forelse ($empty as $e) {{ $e }} @empty none @endforelse
@for ($n = 1; $n <= 3; $n++){{ $n }}@endfor
@switch($items[0])
	@case('a')
	@case('b')
		first-a
		@break
	@default
		other
@endswitch
@php($total = 1)
@php
	$total += 2;
	$label = 'total: ' . $total;
@endphp
{{ $label }}
`,
	})
	got := render(t, set, "list", map[string]any{"Items": []string{"a", "skip", "c"}, "Empty": []string{}})
	want := `1/3:0=a 20 3/3:2=c! 22 none 123 first-a total: 3`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestBladeLayoutsAndIncludes(t *testing.T) {
	set := views(t, map[string]string{
		"layouts/app.blade.html": `<title>@yield('title', 'Default')</title>
@section('nav')<nav>main</nav>@show
@hasSection('aside')<aside>@yield('aside')</aside>@endif
<main>@yield('content')</main>
@stack('scripts')`,
		"page.blade.html": `@extends('layouts.app')
@section('title', $title)
@section('nav')@parent<nav>page</nav>@endsection
@section('content')
	@foreach ($items as $item)
		@include('partials.row', ['extra' => '!'])
	@endforeach
	@includeIf('missing')
	@includeWhen($title, 'partials.row', ['item' => 'when', 'extra' => ''])
	@each('partials.row', ['e1'], 'item')
	@push('scripts')<script>{{ $title }}</script>@endpush
	@prepend('scripts')<script>first</script>@endprepend
	@once<i>once</i>@endonce
@endsection`,
		"partials/row.blade.html": `<li>{{ $item }}{{ $extra ?? '' }}</li>@once<i>row</i>@endonce`,
	})
	got := render(t, set, "page", page{Title: "Home", Items: []string{"a", "b"}})
	// html/template writes the title as a JavaScript string inside <script>.
	want := `<title>Home</title> <nav>main</nav><nav>page</nav><main> <li>a!</li><i>row</i> <li>b!</li> <li>when</li> <li>e1</li> <i>once</i></main> <script>first</script><script>"Home"</script>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestBladeFragments(t *testing.T) {
	set := views(t, map[string]string{
		"posts.blade.html": `<div>@fragment('form')<form>{{ $title }}</form>@endfragment</div>`,
	})
	if got := render(t, set, "posts", page{Title: "x"}); got != `<div><form>x</form></div>` {
		t.Errorf("full page: got %s", got)
	}
	if got := render(t, set, "posts", page{Title: "x"}, "form"); got != `<form>x</form>` {
		t.Errorf("fragment: got %s", got)
	}
}

func TestBladeHelpers(t *testing.T) {
	set := views(t, map[string]string{
		"helpers.blade.html": `<div @class(['p-4', 'active' => $active, 'hidden' => !$active]) @style(['color: red', 'font-weight: bold' => $active])></div>
<input @checked($active) @disabled(false)>
<script>var data = @json($data);</script>
<a href="{{ $url }}">{{ number_format(1234.5, 2) }}</a>`,
	})
	got := render(t, set, "helpers", map[string]any{"Active": true, "Data": map[string]any{"a": 1}, "URL": "javascript:alert(1)"})
	want := `<div class="p-4 active" style="color: red; font-weight: bold;"></div> <input checked > <script>var data = {"a":1};</script> <a href="#ZgotmplZ">1,234.50</a>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestBladeErrorsNameTheBladeLine(t *testing.T) {
	_, err := newViews(map[string]string{"broken.blade.html": "<p>\n@if($a)\n"})
	if err == nil || !strings.Contains(err.Error(), "resources/views/broken.blade.html:2: @if is never closed") {
		t.Errorf("compile error: %v", err)
	}

	_, err = newViews(map[string]string{"greeting.html": "", "greeting.blade.html": ""})
	if err == nil || !strings.Contains(err.Error(), "are both named greeting") {
		t.Errorf("name clash: %v", err)
	}

	set := views(t, map[string]string{"page.blade.html": "<p>\n\n{{ $titel }}</p>"})
	err = renderErr(set, "page", page{})
	if err == nil || !strings.Contains(err.Error(), "resources/views/page.blade.html:3:") || !strings.Contains(err.Error(), "Titel") {
		t.Errorf("render error: %v", err)
	}
}

func TestBladeAnonymousComponents(t *testing.T) {
	set := views(t, map[string]string{
		"components/alert.blade.html": `@props(['type' => 'info', 'message'])
<div {{ $attributes->merge(['class' => 'alert alert-' . $type]) }}>
	@isset($title)<h4 {{ $title->attributes }}>{{ $title }}</h4>@endisset
	{{ $message }}
	@if ($slot->isNotEmpty())<p>{{ $slot }}</p>@endif
</div>`,
		"components/card/index.blade.html": `<section>{{ $slot }}</section>`,
		"components/menu.blade.html":       `@props(['color' => 'gray'])<ul>{{ $slot }}</ul>`,
		"components/menu/item.blade.html":  `@aware(['color' => 'gray'])<li class="{{ $color }}">{{ $slot }}</li>`,
		"page.blade.html": `
<x-alert type="error" :message="$title" class="mb-4" data-id="{{ $user->id }}">
	<x-slot:title class="bold">Oops</x-slot>
	@foreach ($items as $item)<b>{{ $item }}</b>@endforeach
</x-alert>
<x-alert message="plain" />
<x-card>{{ $title }}</x-card>
<x-menu color="purple"><x-menu.item>One</x-menu.item></x-menu>
<x-dynamic-component :component="'card'">dyn</x-dynamic-component>
@foreach ($items as $item)<x-card>{{ $loop->index }}:{{ $item }}</x-card>@endforeach
`,
	})
	got := render(t, set, "page", page{Title: "Failed", Items: []string{"a", "b"}, User: &person{ID: 3}})
	want := `<div class="alert alert-error mb-4" data-id="3"> <h4 class="bold">Oops</h4> Failed <p><b>a</b><b>b</b></p></div> ` +
		`<div class="alert alert-info"> plain </div> ` +
		`<section>Failed</section> <ul><li class="purple">One</li></ul> <section>dyn</section> <section>0:a</section><section>1:b</section>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	_, err := newViews(map[string]string{"page.blade.html": "\n<x-nope />"})
	if err == nil || !strings.Contains(err.Error(), "page.blade.html:2: <x-nope>: there's no component named nope") {
		t.Errorf("unknown component: %v", err)
	}
}

type Alert struct {
	view.Component
	Type    string `prop:"type,required"`
	Count   int
	Title   view.Slot
	mounted string
}

func (a *Alert) Mount(ctx context.Context) error {
	a.mounted = "mounted"
	return nil
}

func (a *Alert) IsError() bool { return a.Type == "error" }

func (a *Alert) Mounted() string { return a.mounted }

func (a *Alert) ShouldRender(ctx context.Context) bool { return a.Type != "hidden" }

type Badge struct {
	view.Component
	Label string
}

func (Badge) Template() string { return `<span {{ $attributes }}>{{ $label }}</span>` }

func TestBladeClassComponents(t *testing.T) {
	set := views(t, map[string]string{
		"components/alert.blade.html": `<div {{ $attributes->class(['alert', 'error' => $isError()]) }}>{{ $title }}|{{ $type }}|{{ $count + 1 }}|{{ $mounted() }}|{{ $slot }}</div>`,
		"page.blade.html": `<x-alert type="error" count="2" id="a"><x-slot:title>T</x-slot>body</x-alert>
<x-alert type="info" :count="$n" />
<x-alert type="hidden" />
<x-badge label="new" class="b" />`,
	}, blade.Component[Alert]("alert"), blade.Component[Badge]("badge"))
	got := render(t, set, "page", map[string]any{"N": 5})
	want := `<div class="alert error" id="a">T|error|3|mounted|body</div> <div class="alert">|info|6|mounted|</div> <span class="b">new</span>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	_, err := newViews(map[string]string{
		"components/alert.blade.html": ``,
		"page.blade.html":             `<x-alert count="1" />`,
	}, blade.Component[Alert]("alert"))
	if err == nil || !strings.Contains(err.Error(), "<x-alert> needs the type attribute") {
		t.Errorf("missing required prop: %v", err)
	}

	set = views(t, map[string]string{
		"components/alert.blade.html": ``,
		"page.blade.html":             `<x-alert type="x" count="many" />`,
	}, blade.Component[Alert]("alert"))
	if err := renderErr(set, "page", nil); err == nil || !strings.Contains(err.Error(), "the count attribute") {
		t.Errorf("bad prop: %v", err)
	}
}

type money struct{ cents int64 }

type metrics struct{ revenue int }

func (m *metrics) MonthlyRevenue(ctx context.Context) int { return m.revenue }

func TestBladeExtensions(t *testing.T) {
	set := views(t, map[string]string{
		"page.blade.html": `@money($price) @shout('hi')
@disk('s3') on s3 @elsedisk('local') local @enddisk
@unlessdisk('s3') not s3 @enddisk
{{ $total }}
@use('OrderStatus', 'Status')
@if ($status === Status::Shipped) shipped @endif
{{ Format::upper('x') }}
@inject('metrics', 'metrics')
{{ $metrics->monthlyRevenue() }}
@@today`,
	},
		blade.Directive("money", func(args *blade.Args) (string, error) {
			return "{{printf \"$%.2f\" " + args.Expr(0) + "}}", args.Err()
		}),
		blade.Directive("shout", func(args *blade.Args) (string, error) {
			return "{{upper " + args.Expr(0) + "}}!", args.Err()
		}),
		blade.If("disk", func(ctx context.Context, name string) bool { return name == "local" }),
		blade.Stringable(func(m money) string { return "€" + strings.Repeat("9", int(m.cents)) }),
		blade.Expose("OrderStatus", map[string]any{"Shipped": "shipped"}),
		blade.Expose("Format", map[string]any{"upper": strings.ToUpper}),
		blade.Inject("metrics", func(ctx context.Context) any { return &metrics{revenue: 42} }),
		blade.Precompile(func(source string) string { return strings.ReplaceAll(source, "@@today", "TODAY") }),
	)
	got := render(t, set, "page", map[string]any{"Price": 3.5, "Total": money{cents: 2}, "Status": "shipped"})
	want := `$3.50 HI! local not s3 €99 shipped X 42 TODAY`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	_, err := newViews(map[string]string{"page.blade.html": `{{ Status::Shipped }}`})
	if err == nil || !strings.Contains(err.Error(), "unknown class Status") {
		t.Errorf("class without @use: %v", err)
	}
}

func TestBladeTextViewsDontEscape(t *testing.T) {
	set := views(t, map[string]string{"mail/welcome.blade.txt": "Hi {{ $name }},\n@if ($admin)You're an admin.@endif\n"})
	var text bytes.Buffer
	if err := set.RenderText(context.Background(), &text, "mail.welcome", map[string]any{"Name": "<Taylor>", "Admin": true}); err != nil {
		t.Fatal(err)
	}
	if got, want := text.String(), "Hi <Taylor>,\nYou're an admin."; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}

func TestBladeAttributesKeepContextualEscaping(t *testing.T) {
	set := views(t, map[string]string{
		"components/link.blade.html": `<a {{ $attributes }}>go</a>`,
		"page.blade.html":            `<x-link :href="$body" :onclick="$title" /><x-link href="javascript:void(0)" onclick="save()" />`,
	})
	got := render(t, set, "page", page{Title: "alert(1)", Body: "javascript:alert(1)"})
	want := `<a href="#ZgotmplZ" onclick="&#34;alert(1)&#34;">go</a><a href="javascript:void(0)" onclick="save()">go</a>`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestBladeStacksReachLayoutsRenderedByName(t *testing.T) {
	set := views(t, map[string]string{
		"layout.blade.html": `<head>@stack('css')</head><script>@stack('js')</script>@yield('body')`,
		"child.blade.html":  `@extends('layout')@push('css')<style></style>@endpush @push('js')go()@endpush @section('body')ok @endsection`,
		"page.blade.html":   `@include($title)`,
	})
	if got, want := render(t, set, "page", page{Title: "child"}), `<head><style></style></head><script>go()</script>ok`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestBladeDynamicComponentsFindViewsLikeTags(t *testing.T) {
	set := views(t, map[string]string{
		"components/card/card.blade.html": `<section>{{ $slot }}</section>`,
		"components/menu.blade.html":      `@props(['color' => 'gray'])<ul>{{ $slot }}</ul>`,
		"components/wrapper.blade.html":   `<div>{{ $slot }}</div>`,
		"components/menu/item.blade.html": `@aware(['color' => 'gray'])<li class="{{ $color }}">{{ $slot }}</li>`,
		"page.blade.html": `<x-dynamic-component component="card">a</x-dynamic-component>` +
			`<x-dynamic-component :component="'card'">b</x-dynamic-component>` +
			`<x-menu color="red"><x-wrapper><x-menu.item>c</x-menu.item></x-wrapper></x-menu>`,
	})
	want := `<section>a</section><section>b</section><ul><div><li class="red">c</li></div></ul>`
	if got := render(t, set, "page", page{}); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestBladeConditionsUsePHPTruthiness(t *testing.T) {
	set := views(t, map[string]string{
		"page.blade.html": `@if ($zero)if @endif @unless ($zero)unless @endunless {{ !$zero ? 'not' : '' }} ` +
			`{{ $zero || $none ? 'or' : 'neither' }} {{ $zero ?: 'elvis' }} <i @class(['count' => $count, 'items' => $items, 'on' => $on])></i>`,
	})
	data := map[string]any{"Zero": "0", "None": []string{}, "Count": int64(0), "Items": []string{}, "On": int64(2)}
	if got, want := render(t, set, "page", data), `unless not neither elvis <i class="on"></i>`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestBladeInjectionsReachSections(t *testing.T) {
	set := views(t, map[string]string{
		"layout.blade.html": `@yield('body')`,
		"page.blade.html":   "@extends('layout')\n@inject('site', 'site')\n@section('body'){{ $site }}@endsection",
	}, blade.Inject("site", func(context.Context) any { return "Laravel" }))
	if got := render(t, set, "page", nil); got != "Laravel" {
		t.Errorf("got %q", got)
	}
}

func TestBladeRendersConcurrently(t *testing.T) {
	set := views(t, map[string]string{
		"layout.blade.html": `@stack('s')|@yield('body')`,
		"page.blade.html":   `@extends('layout')@section('body'){{ $title }}@endsection @push('s'){{ $title }}@endpush @once!@endonce`,
	})
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			title := strconv.Itoa(i)
			if got, want := render(t, set, "page", page{Title: title}), "!"+title+"|"+title; got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
	wg.Wait()
}
