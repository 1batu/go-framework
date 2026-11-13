# Asset bundling (Vite)

- [Introduction](#introduction)
- [Running Vite](#running-vite)
- [Loading your scripts and styles](#loading-your-scripts-and-styles)
- [Processing static assets](#processing-static-assets)
    - [In JavaScript and CSS](#in-javascript-and-css)
    - [In views](#in-views)
- [Environment variables](#environment-variables)
- [Vite in tests](#vite-in-tests)

<a name="introduction"></a>
## Introduction

Browsers can't load TypeScript, JSX, or Tailwind's CSS as you write them, and every file you ship should change its name when its contents change, so visitors never keep a stale copy. [Vite](https://vite.dev) handles both: while you develop, it serves your assets with instant updates, and for production it bundles them into versioned files.

The [application skeleton](installation.md) comes with Vite set up for React, TypeScript, Tailwind, and [Inertia](inertia.md). Your scripts live in `resources/js`, your styles in `resources/css`, and `vite.config.ts` lists them for Laravel's Vite plugin. Laravel reads what Vite builds, so your views load the right files in development and in production.

<a name="running-vite"></a>
## Running Vite

`npm run dev` starts Vite's development server alongside your application, as [Installation](installation.md#running-the-application) describes. Vite watches `resources`, and your open pages update as you save. To run Vite on its own, run `npm run dev:vite`.

Before you deploy, build your assets:

```shell
npm run build
```

The build goes to `public/build`, with a manifest that maps each source file to its versioned copy. Laravel reads the manifest when your views load assets. Outside [debug mode](errors.md#debug-mode), it reads the manifest once, so restart your application after you rebuild.

<a name="loading-your-scripts-and-styles"></a>
## Loading your scripts and styles

Vite starts from entry points: the files your pages load, which import everything else. List them in `input` in `vite.config.ts`:

```ts
laravel({
    input: ['resources/css/app.css', 'resources/js/app.tsx'],
}),
```

Then load them in the `<head>` of your layout with `view.Vite`. It writes the `<script>` and `<link>` tags, from the development server while it runs and from the build otherwise, along with the CSS that each script imports:

```templ
package views

import "github.com/laravel/go-framework/view"

templ Layout(title string) {
	<!DOCTYPE html>
	<html lang="en">
		<head>
			<title>{ title }</title>
			@view.ViteReactRefresh()
			@view.Vite("resources/css/app.css", "resources/js/app.tsx")
		</head>
		<body>
			{ children... }
		</body>
	</html>
}
```

`view.ViteReactRefresh` turns on React Fast Refresh while the development server runs, and renders nothing otherwise. Place it before `view.Vite`, and leave it out when you don't use React. An Inertia application loads its scripts the same way, in its [root view](inertia.md#the-root-view).

Until you run `npm run build` or `npm run dev`, `view.Vite` writes an HTML comment in place of the tags and logs a warning, so a page with no styles usually means there's no build yet.

<a name="processing-static-assets"></a>
## Processing static assets

Images and fonts change too, and a versioned name lets browsers cache them for good. Vite versions every file your scripts, styles, or views refer to through it. A file in `public` that you link by its absolute path, such as `/favicon.ico`, skips Vite, and Laravel serves it as it is.

<a name="in-javascript-and-css"></a>
### In JavaScript and CSS

Import an image in a script, or refer to it by a relative path in CSS, and Vite puts a versioned copy in the build. The skeleton's welcome page imports its images this way:

```tsx
import laravel from '../../images/laravel.svg';

export default function Welcome() {
    return <img src={laravel} alt="Laravel" />;
}
```

Relative paths start from the file that refers to them, so `../../images` in `resources/js/pages` is `resources/images`.

<a name="in-views"></a>
### In views

A templ view can't import a file, so tell Vite about the files your views use with the plugin's `assets` option:

```ts
laravel({
    input: 'resources/js/app.tsx',
    assets: ['resources/images/**', 'resources/fonts/**'],
}),
```

`npm run build` now versions those files, and `view.ViteAsset` returns a file's URL by its path in your application:

```templ
<img src={ view.ViteAsset(ctx, "resources/images/logo.png") } alt="Acme"/>
```

While the development server runs, the URL is the server's. A file that the build doesn't have, such as one outside `assets` or one added since your last build, fails the render with an error that names it. `view.ViteAsset` needs only the application, so it works in [mail views](mail.md#mail-views) and views that jobs render too.

<a name="environment-variables"></a>
## Environment variables

Vite reads your `.env` file too, and passes the variables whose names start with `VITE_` to your scripts:

```ini
VITE_SENTRY_DSN=https://4f2a9c1b@o1.ingest.sentry.io/7
```

```ts
const dsn = import.meta.env.VITE_SENTRY_DSN;
```

> [!WARNING]
> Every `VITE_` variable ends up in the JavaScript that browsers download, so never give one a secret.

<a name="vite-in-tests"></a>
## Vite in tests

Your tests don't need a build. With none, `view.Vite` writes its comment, and `view.ViteAsset` returns an empty URL, so pages render and your assertions still see their content. Both log a warning. With a build, they work as they do in production, so a test catches a `view.ViteAsset` path that the build doesn't have.
