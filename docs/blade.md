# Blade templates

- [Introduction](#introduction)
- [Creating Blade views](#creating-blade-views)
    - [Variables and data](#variables-and-data)
- [Displaying data](#displaying-data)
    - [Raw output](#raw-output)
    - [Blade and JavaScript frameworks](#blade-and-javascript-frameworks)
    - [Comments](#comments)
- [Expressions](#expressions)
    - [Functions](#functions)
- [Directives](#directives)
    - [If statements](#if-statements)
    - [Authentication and authorization](#authentication-and-authorization)
    - [Switch statements](#switch-statements)
    - [Loops](#loops)
    - [The loop variable](#the-loop-variable)
    - [Conditional classes and attributes](#conditional-classes-and-attributes)
    - [Forms](#forms)
    - [Raw PHP blocks](#raw-php-blocks)
- [Layouts](#layouts)
    - [Extending a layout](#extending-a-layout)
    - [Including subviews](#including-subviews)
    - [Stacks](#stacks)
    - [The once directive](#the-once-directive)
    - [Fragments](#fragments)
- [Components](#components)
    - [Anonymous components](#anonymous-components)
    - [Attributes](#attributes)
    - [Slots](#slots)
    - [Class components](#class-components)
    - [Dynamic components](#dynamic-components)
    - [Package components](#package-components)
- [Extending Blade](#extending-blade)
    - [Custom directives](#custom-directives)
    - [Custom if statements](#custom-if-statements)
    - [Displaying your own types](#displaying-your-own-types)
    - [Injecting services](#injecting-services)
    - [Importing values with use](#importing-values-with-use)
- [Rendering inline Blade templates](#rendering-inline-blade-templates)
- [Differences from Blade for PHP](#differences-from-blade-for-php)

<a name="introduction"></a>
## Introduction

Blade is the templating language of Laravel for PHP. Laravel for Go reads Blade views too, so you may write `{{ $post->title }}`, `@foreach`, `@extends`, and `<x-alert>` in the same way you would in a PHP application.

A Blade view compiles to Go's [`html/template`](https://pkg.go.dev/html/template) when the application starts. A Blade view therefore escapes each value for the place it appears, and it uses the same helpers, [reloading](views.md#reloading-and-deploying-views), [fragments](views.md#rendering-fragments), and [test assertions](views.md#testing-views) as any other [view](views.md). You may mix Blade views and plain [templates](templates.md) in one application, and one may include the other.

<a name="creating-blade-views"></a>
## Creating Blade views

To create a Blade view, place a file with the `.blade.html` extension in `resources/views`. The view's name leaves out `.blade.html`, so `resources/views/posts/show.blade.html` is the `posts.show` view:

```html
<!-- resources/views/posts/show.blade.html -->

<article>
    <h1>{{ $post->title }}</h1>
    <p>Written by {{ $post->author->name }}</p>
</article>
```

```go
func Show(r *web.Request) *web.Response {
	post, err := models.Query[models.Post]().Find(r.Context(), r.PathValue("post"))
	if err != nil {
		return web.Fail(err)
	}

	return web.View("posts.show", map[string]any{"Post": post})
}
```

Plain-text views for [mail](mail.md) use the `.blade.txt` extension. Their output isn't escaped as HTML. One directory can't hold both `welcome.html` and `welcome.blade.html`, because both files would be the `welcome` view.

<a name="variables-and-data"></a>
### Variables and data

A view reads its data through variables. Laravel turns each variable's name into a Go field name, so `$post` reads the `Post` field of a struct, or the `Post` key of a map. Snake case and camel case names both work, and common initialisms are upper case, so `$created_at` reads `CreatedAt` and `$avatar_url` reads `AvatarURL`.

The same rule applies to properties and methods. `$post->author->name` reads `Post.Author.Name`, and `$post->excerpt(20)` calls the `Excerpt` method with `20`. A method whose first parameter is a `context.Context` receives the context of the render.

A variable that a directive sets, such as the `$post` of `@foreach ($posts as $post)`, exists until the directive's block ends. Using it after the block is a compile error, so a misspelled name fails when the application starts rather than when a page renders.

<a name="displaying-data"></a>
## Displaying data

`{{ }}` displays a value, escaped for where it appears. `nil` displays nothing, `true` displays `1`, and a type with a `String` method displays the method's result:

```html
<p>Hello, {{ $name }}.</p>
<p>You have {{ count($messages) }} new messages.</p>
```

<a name="raw-output"></a>
### Raw output

`{!! !!}` displays a value without escaping it as HTML text:

```html
<div>{!! $post->body !!}</div>
```

> [!WARNING]
> Use `{!! !!}` only with HTML that your application wrote or sanitized. A user's raw input in `{!! !!}` is a cross-site scripting hole.

<a name="blade-and-javascript-frameworks"></a>
### Blade and JavaScript frameworks

Some JavaScript frameworks also use `{{ }}`. Write `@{{ }}` to leave the braces for the framework, or wrap a larger block in `@verbatim` and `@endverbatim`. Write `@@` before a word to show a literal `@`, as in `@@if`.

To hand a value to JavaScript, `@json` writes it as JSON, and `@js` writes it as a JavaScript expression:

```html
<script>
    const app = @json($settings);
    const name = @js($user->name);
</script>
```

<a name="comments"></a>
### Comments

Blade comments don't appear in the HTML that the view returns:

```html
{{-- This comment won't be in the rendered HTML --}}
```

<a name="expressions"></a>
## Expressions

Blade for Go understands the parts of PHP that views use. Anything else is a compile error that names the file and line.

| Syntax | Example |
| --- | --- |
| Variables, properties, and methods | `$user`, `$user->name`, `$user->isAdmin()` |
| Nullsafe access | `$user?->team?->name` |
| Array access | `$settings['theme']`, `$items[0]` |
| Strings, with interpolation in double quotes | `'Hello'`, `"Hello, {$name}"` |
| Arrays | `[1, 2, 3]`, `['class' => 'active']` |
| Arithmetic and concatenation | `$price * 2`, `'Hello, ' . $name` |
| Comparison | `==`, `===`, `!=`, `!==`, `<`, `<=`, `>`, `>=`, `<=>` |
| Logic | `&&`, `\|\|`, `!`, `and`, `or` |
| Ternary and null coalescing | `$a ? $b : $c`, `$a ?: $b`, `$a ?? 'default'` |
| Casts | `(int) $count`, `(string) $id` |
| Values that you [expose](#importing-values-with-use) | `Status::Shipped` |

Comparison follows PHP's rules, so `1 == '1'` is true and `1 === '1'` is false. `??` and `isset` don't fail on a missing field or key.

<a name="functions"></a>
### Functions

A view may call Laravel's [template helpers](templates.md#laravels-helpers) and the functions in your `ViewFuncs` option by name, as in `{{ route('posts.show', ['post' => $post->id]) }}` or `{{ money($order->total) }}`. Blade for Go also translates these PHP functions to their Go equivalents:

`asset`, `auth`, `config`, `count`, `csrf_field`, `csrf_token`, `dump`, `e`, `empty`, `explode`, `implode`, `in_array`, `is_null`, `json_encode`, `lcfirst`, `mb_strlen`, `method_field`, `now`, `number_format`, `old`, `request`, `route`, `session`, `sprintf`, `str_contains`, `str_repeat`, `str_replace`, `strlen`, `strtolower`, `strtoupper`, `trim`, `ucfirst`, `ucwords`, `url`, `vite`, `array_keys`, and `array_values`.

Calling any other function is a compile error. To give views a function of your own, add it to [`ViewFuncs`](templates.md#functions-of-your-own).

<a name="directives"></a>
## Directives

<a name="if-statements"></a>
### If statements

`@if`, `@elseif`, `@else`, and `@endif` work as they do in PHP. `@unless` renders its content when the condition is false. `@isset` and `@empty` check whether a value is set or empty:

```html
@if (count($records) === 1)
    I have one record!
@elseif (count($records) > 1)
    I have multiple records!
@else
    I don't have any records!
@endif

@isset($records)
    {{-- $records is defined and is not null --}}
@endisset
```

`@env('local')` and `@production` check the application's environment. `@hasSection('navigation')` and `@sectionMissing('navigation')` check whether a child view filled a [section](#extending-a-layout). `@session('status')` renders its content when the session has the key, with its value in `$value`:

```html
@session('status')
    <div class="alert">{{ $value }}</div>
@endsession
```

<a name="authentication-and-authorization"></a>
### Authentication and authorization

`@auth` renders its content for a logged-in user, and `@guest` renders it for a guest. `auth()->user()` returns the user:

```html
@auth
    <span>{{ auth()->user()->name }}</span>
@endauth

@guest
    <a href="{{ route('login') }}">Log in</a>
@endguest
```

`@can`, `@cannot`, and `@canany` check an [ability](authorization.md). A Go view can't look a policy up by name, so pass the ability itself, from a function in your `ViewFuncs`, as the [templates guide](templates.md#users-and-abilities) shows:

```html
@can(updatePost($post))
    <a href="{{ route('posts.edit', ['post' => $post->id]) }}">Edit</a>
@endcan
```

`@error('title')` renders its content when the field has a validation error, with the first message in `$message`. `$errors` is the request's [error bag](validation.md), with the `any`, `has`, `first`, `get`, `all`, and `count` methods:

```html
<input name="title" value="{{ old('title') }}">

@error('title')
    <p class="error">{{ $message }}</p>
@enderror
```

<a name="switch-statements"></a>
### Switch statements

`@switch`, `@case`, `@default`, and `@endswitch` choose one block. `@break` after a case is optional, since a case with content never falls through to the next one. Cases written one after another share the block that follows them:

```html
@switch($status)
    @case('shipped')
    @case('delivered')
        On its way
        @break
    @default
        Processing
@endswitch
```

<a name="loops"></a>
### Loops

`@foreach` loops over a slice, a map, a Blade array, or an `iter.Seq`. `@forelse` adds an `@empty` block for an empty list, and `@for` counts:

```html
@foreach ($users as $user)
    <p>This is user {{ $user->id }}</p>
@endforeach

@foreach ($prices as $plan => $price)
    <p>{{ $plan }}: {{ $price }}</p>
@endforeach

@forelse ($users as $user)
    <li>{{ $user->name }}</li>
@empty
    <p>No users</p>
@endforelse

@for ($i = 0; $i < 10; $i++)
    The current value is {{ $i }}
@endfor
```

`@continue` and `@break` skip an item or end the loop, and may take a condition, as in `@continue($user->type == 1)`. Blade for Go has no `@while`, so loop over a list instead.

<a name="the-loop-variable"></a>
### The loop variable

Inside `@foreach` and `@forelse`, `$loop` describes the current item:

| Property | Description |
| --- | --- |
| `$loop->index` | The index of the current item, starting at 0. |
| `$loop->iteration` | The current iteration, starting at 1. |
| `$loop->remaining` | The number of items after the current one. |
| `$loop->count` | The number of items in the list. |
| `$loop->first` | Whether this is the first item. |
| `$loop->last` | Whether this is the last item. |
| `$loop->even` | Whether this is an even iteration. |
| `$loop->odd` | Whether this is an odd iteration. |
| `$loop->depth` | The nesting level of the loop, starting at 1. |
| `$loop->parent` | The parent loop's variable, in a nested loop. |

<a name="conditional-classes-and-attributes"></a>
### Conditional classes and attributes

`@class` writes a `class` attribute from an array. A key with a condition applies only when the condition is true. `@style` does the same for inline styles:

```html
<span @class(['p-4', 'font-bold' => $isActive, 'bg-red' => $hasError])></span>

<span @style(['background-color: red', 'font-weight: bold' => $isActive])></span>
```

`@checked`, `@selected`, `@disabled`, `@readonly`, and `@required` write their attribute when the condition is true:

```html
<input type="checkbox" name="active" @checked(old('active', $user->active))>
```

<a name="forms"></a>
### Forms

`@csrf` writes the hidden [CSRF](csrf.md) token field, and `@method('PUT')` writes the hidden field that sets the request's method:

```html
<form method="POST" action="{{ route('posts.update', ['post' => $post->id]) }}">
    @csrf
    @method('PUT')
</form>
```

`@vite('resources/js/app.js')` writes the tags for [Vite](vite.md) assets, and `@viteReactRefresh` writes React's refresh script in development.

<a name="raw-php-blocks"></a>
### Raw PHP blocks

`@php` sets variables. It takes assignments only, either inline or as a block:

```html
@php($total = 0)

@php
    $discount = $order->discount ?? 0;
    $total = $order->subtotal - $discount;
@endphp
```

Any other PHP statement is a compile error. Calculations that need more than an assignment belong in your handler or in a function in `ViewFuncs`.

<a name="layouts"></a>
## Layouts

<a name="extending-a-layout"></a>
### Extending a layout

A layout defines the page's shared HTML and yields to its children with `@yield`:

```html
<!-- resources/views/layouts/app.blade.html -->

<html>
    <head>
        <title>App Name - @yield('title')</title>
    </head>
    <body>
        @section('sidebar')
            This is the master sidebar.
        @show

        <div class="container">
            @yield('content')
        </div>
    </body>
</html>
```

A child view names its layout with `@extends` and fills the sections. `@parent` adds the layout's content of the section:

```html
<!-- resources/views/child.blade.html -->

@extends('layouts.app')

@section('title', 'Page Title')

@section('sidebar')
    @parent

    <p>This is appended to the master sidebar.</p>
@endsection

@section('content')
    <p>This is my body content.</p>
@endsection
```

`@yield` may take a default, as in `@yield('title', 'Home')`.

<a name="including-subviews"></a>
### Including subviews

`@include` renders another view with the current variables, plus any that you pass:

```html
@include('shared.errors')

@include('view.name', ['status' => 'complete'])
```

`@includeIf` skips a view that doesn't exist. `@includeWhen` and `@includeUnless` include a view when a condition is true or false. `@includeFirst` includes the first view that exists. `@each('view.name', $jobs, 'job')` includes a view for each item of a list.

<a name="stacks"></a>
### Stacks

`@push` adds content to a named stack, which a layout renders with `@stack`. Pushes from child views and components all reach the layout, even when they render after the stack:

```html
@push('scripts')
    <script src="/example.js"></script>
@endpush
```

```html
<head>
    @stack('scripts')
</head>
```

`@prepend` adds content to the start of a stack. `@pushOnce` and `@prependOnce` add it once per page, however many times the view renders. `@pushIf($condition, 'scripts')` pushes only when the condition is true.

<a name="the-once-directive"></a>
### The once directive

`@once` renders its content once per page, which suits a script that a component needs no matter how many times the component appears:

```html
@once
    @push('scripts')
        <script>
            // Your custom JavaScript...
        </script>
    @endpush
@endonce
```

<a name="fragments"></a>
### Fragments

`@fragment` names part of a view that a handler may render alone, as [htmx](https://htmx.org) requests need. The handler restricts the response to the fragment with [`Fragment`](views.md#rendering-fragments):

```html
@fragment('user-list')
    <ul>
        @foreach ($users as $user)
            <li>{{ $user->name }}</li>
        @endforeach
    </ul>
@endfragment
```

```go
return web.View("dashboard", data).Fragment("user-list")
```

<a name="components"></a>
## Components

<a name="anonymous-components"></a>
### Anonymous components

A component is a view under `resources/views/components` that other views render with an `<x-` tag. `resources/views/components/alert.blade.html` is the `<x-alert>` component, and `components/forms/input.blade.html` is `<x-forms.input>`. A component in `components/card/index.blade.html` or `components/card/card.blade.html` is `<x-card>`.

`@props` declares the component's props, with any defaults:

```html
<!-- resources/views/components/alert.blade.html -->

@props(['type' => 'info', 'message'])

<div {{ $attributes->merge(['class' => 'alert alert-' . $type]) }}>
    {{ $message }}
</div>
```

```html
<x-alert type="error" :message="$message" class="mb-4" />
```

An attribute with a `:` prefix passes a Blade expression, and one without passes a string. `:$message` is short for `:message="$message"`. A prop name in kebab case, such as `alert-type`, is `$alertType` in the component.

A child component reads a value from its parent component with `@aware`, as in `@aware(['color' => 'gray'])`.

<a name="attributes"></a>
### Attributes

`$attributes` holds the tag's attributes that aren't props. `{{ $attributes }}` writes them. A `true` value writes the attribute's name alone, and a `false` or `nil` value leaves the attribute out.

A value that the tag writes as text, such as `href="/home"`, is written as it is. A bound or echoed value is escaped for its attribute as `html/template` escapes `{{ }}`. For example, a `javascript:` URL in `:href` becomes `#ZgotmplZ`, and a value in `:onclick` becomes a JavaScript string.

`merge` adds default attributes. A given `class` or `style` adds to the default, and any other given attribute replaces its default:

```html
<div {{ $attributes->merge(['class' => 'alert', 'role' => 'alert']) }}>
    {{ $slot }}
</div>
```

`$attributes` also has the `class`, `only`, `except`, `has`, `hasAny`, `get`, `whereStartsWith`, `whereDoesntStartWith`, `first`, and `prepends` methods of Blade for PHP. In Go, these are the methods of [`view.Attributes`](https://pkg.go.dev/go.laravel.com/view#Attributes).

<a name="slots"></a>
### Slots

`$slot` holds the content between the component's tags. A named slot uses an `<x-slot>` tag, and the component reads it by name:

```html
<x-alert>
    <x-slot:title>Server error</x-slot>

    <strong>Whoops!</strong> Something went wrong!
</x-alert>
```

```html
<!-- resources/views/components/alert.blade.html -->

<div class="alert">
    <h2 {{ $title->attributes->class(['font-bold']) }}>{{ $title }}</h2>
    {{ $slot }}
</div>
```

A slot has the `isEmpty`, `isNotEmpty`, and `hasActualContent` methods, and its tag's attributes in `$title->attributes`. The content of a slot has the variables of the view that wrote it.

<a name="class-components"></a>
### Class components

A class component is a Go struct that prepares data for its view. The struct embeds `view.Component`, and its exported fields are its props:

```go
package components

import (
	"context"

	"go.laravel.com/view"

	"app/services"
)

type Alert struct {
	view.Component
	Type    string `prop:"type"`
	Message string `prop:"message,required"`
	Icon    string `prop:"-"`
}

func (a *Alert) Mount(ctx context.Context) error {
	a.Icon = services.From(ctx).Icons.For(a.Type)

	return nil
}

func (a *Alert) IsError() bool {
	return a.Type == "error"
}
```

A field's prop name is its name in kebab case, such as `alert-type` for `AlertType`, or the name in its `prop` tag. `required` fails the view when the tag doesn't set the prop, and `-` hides a field from the tag.

Register the component in the `Blade` option in `bootstrap/app.go`:

```go
import (
	"go.laravel.com/blade"

	"app/components"
)

Blade: []blade.Extension{
	blade.Component[components.Alert]("alert"),
},
```

`<x-alert>` now renders `resources/views/components/alert.blade.html` with the struct's fields and methods as variables:

```html
<div {{ $attributes->class(['alert', 'alert-danger' => $isError()]) }}>
    {{ $icon }} {{ $message }}
</div>
```

A component's pointer may have these methods:

- `Mount(ctx context.Context) error` runs after the tag sets the props, as a PHP component's constructor does. It may read [services](services.md) and the request from `ctx`.
- `ShouldRender(ctx context.Context) bool` skips the component when it returns `false`.
- `View() string` names the component's view, in place of `components.<name>`.
- `Template() string` returns the component's Blade source, for a component without a view file.

<a name="dynamic-components"></a>
### Dynamic components

`<x-dynamic-component>` renders the component that its `component` attribute names:

```html
<x-dynamic-component :component="$componentName" class="mt-4" />
```

<a name="package-components"></a>
### Package components

A [package's](packages.md) views have a namespace, so its components use `::` in the tag. `<x-billing::invoice>` renders the `billing::components.invoice` view. A package registers class components and other Blade extensions with `app.Blade` in its `Register` method:

```go
func (p *Package) Register(app *laravel.Registrar) error {
	app.Views("billing", views.Files)
	app.Blade(blade.Component[components.Invoice]("billing::invoice"))

	return nil
}
```

<a name="extending-blade"></a>
## Extending Blade

Every extension goes in the `Blade` option in `bootstrap/app.go`, or in a package's `app.Blade`.

<a name="custom-directives"></a>
### Custom directives

A PHP directive returns PHP code. A Go directive returns `html/template` source, which may call your `ViewFuncs`. `args.Expr` compiles one of the directive's arguments into a template operand:

```go
// bootstrap/app.go
ViewFuncs: func(ctx context.Context) template.FuncMap {
	return template.FuncMap{
		"money": func(cents int) string { return number.Cents(cents, "USD") },
	}
},

Blade: []blade.Extension{
	blade.Directive("money", func(args *blade.Args) (string, error) {
		return "{{ money " + args.Expr(0) + " }}", args.Err()
	}),
},
```

```html
<td>@money($order->total)</td>
```

The source is parsed with the view, so `html/template` escapes what it writes. `args.Raw` returns the arguments as the view wrote them, and `args.Len` counts them.

<a name="custom-if-statements"></a>
### Custom if statements

`blade.If` registers a condition. Its function returns a `bool` and may take the render's `context.Context` first:

```go
blade.If("disk", func(ctx context.Context, name string) bool {
	return config.From(ctx).Filesystems.Default == name
}),
```

```html
@disk('local')
    <!-- The application is using the local disk... -->
@elsedisk('s3')
    <!-- The application is using the s3 disk... -->
@else
    <!-- The application is using some other disk... -->
@enddisk

@unlessdisk('local')
    <!-- The application is not using the local disk... -->
@enddisk
```

<a name="displaying-your-own-types"></a>
### Displaying your own types

A type with a `String` method already displays with it. For a type that you don't own, `blade.Stringable` registers a function that displays it:

```go
blade.Stringable(func(m money.Money) string { return m.Format("en_US") }),
```

<a name="injecting-services"></a>
### Injecting services

`@inject` gives a view one of your [services](services.md) as a variable. The second argument names a field of your services struct:

```html
@inject('metrics', 'Metrics')

<div>Monthly revenue: {{ $metrics->monthlyRevenue() }}</div>
```

`@inject` also resolves a package's services by their type's name, and `config`, `db`, and `storage`. To give views something else, register it with `blade.Inject`:

```go
blade.Inject("geo", func(ctx context.Context) any { return geo.For(ctx) }),
```

Your services are built after the views compile, so an unknown name fails when the view renders.

<a name="importing-values-with-use"></a>
### Importing values with use

A PHP view imports classes with `@use`. A Go view imports values and functions that you expose with `blade.Expose`:

```go
blade.Expose("OrderStatus", map[string]any{
	"Pending": orders.Pending,
	"Shipped": orders.Shipped,
	"Label":   orders.StatusLabel,
}),
```

```html
@use('OrderStatus', 'Status')

@if ($order->status === Status::Shipped)
    {{ Status::Label($order->status) }}
@endif
```

The second argument is an alias, and is optional. A function member may take the render's `context.Context` first. Like PHP's `use`, an import applies to its own file only, so a view that it includes needs its own `@use`.

<a name="rendering-inline-blade-templates"></a>
## Rendering inline Blade templates

`blade.Render` renders Blade source written as a string, with the application's components and extensions. Each source compiles once and stays compiled until the views reload, so pass sources from a fixed set rather than building them from data:

```go
html, err := blade.Render(r.Context(), "Hello, {{ $name }}", map[string]any{"Name": "Julian"})
```

<a name="differences-from-blade-for-php"></a>
## Differences from Blade for PHP

Blade for Go compiles to `html/template` rather than PHP, so a few things differ:

- Expressions are the subset of PHP that the [expressions](#expressions) section lists. Closures, `new`, `match`, and named arguments are compile errors.
- `@php` takes assignments only, and a `@case` with content never falls through to the next case.
- `@can` takes an ability, not an ability's name.
- `@while`, `@unset`, `@component`, and `@slot` aren't available. Write components as `<x-` tags.
- `@lang`, `@choice`, and `__()` aren't available, because Laravel for Go has no translations yet.
- `$this`, `app()`, and Livewire's directives need PHP and aren't available.
- `@inject` checks its service's name when the view renders, not when it compiles.
