# Asset pipeline

<!-- doctest:strict -->

Assets are the files a page loads besides its HTML: stylesheets, scripts, images
and fonts. A `staticAssets` section in `config/services.yaml` serves them from a
public directory and adds the template filter `asset`, which writes their URLs.
By default each URL contains a hash of the file's content, so browsers can cache
it without checking again: a changed file gets a new URL when the app is rebuilt
or restarted.

| You want to | See |
|---|---|
| Serve CSS, scripts and images | [Serve a stylesheet](#serve-a-stylesheet) |
| Change the URL prefix, caching or hashing | [Options](#options) |
| See edits without a restart | [Options](#options), with `dev: true` |
| Serve assets behind a login gate | [Middleware](#middleware) |
| Know which files are never served | [File delivery and containment](#file-delivery-and-containment) |
| Serve gzip files made in advance | [Precompressed files](#precompressed-files) |
| Compile TypeScript or Sass, or embed files in a binary | [Build pipeline and bundling](#build-pipeline-and-bundling) |

## Serve a stylesheet

Create `public/app.css`:

<!-- doctest:file public/app.css -->
```css
body { color: navy; }
```

Create `templates/page.html`. Use the filter rather than hard-coding a hash:

<!-- doctest:file templates/page.html -->
```html
<link rel="stylesheet" href="{{ 'app.css' | asset }}">
<h1>Assets</h1>
```

Turn on views and the asset pipeline in `config/services.yaml`:

<!-- doctest:file config/services.yaml -->
```yaml
views:
  dir: templates
staticAssets:
  dir: public
```

This complete program renders the page and fetches its stylesheet in process.
The section mounts the pipeline when the app starts, here when the
`TestClient` is built:

<!-- doctest:run -->
```gb
import gebweb;
import gebweb.assets as assets;
import io;

@Controller("/page")
class AssetPage extends gebweb.Controller {
    @Get("")
    func page(gebweb.Request request): gebweb.Response {
        return this.view(request, "page.html", {});
    }
}

let app = gebweb.app();
let client = gebweb.TestClient(app);
string url = assets.assetUrl(app.assetConfig as assets.AssetConfig, "app.css");
let response = client.get(url);
io.println(url);
io.println(client.get("/page").text().contains(url));
io.println(response.status);
io.println(response.headers["Content-Type"]);
io.println(response.headers["Cache-Control"]);
io.println(response.text().trim());
io.println(client.get("/assets/app.css").status);
```

```text
/assets/app-b697f407.css
true
200
text/css
public, max-age=31536000, immutable
body { color: navy; }
404
```

The eight hexadecimal characters are the start of the file's SHA-256 digest,
including its trailing newline. Subdirectories are preserved:
`img/logo.svg` becomes `img/logo-<hash>.svg`. A missing logical name falls back
to `/assets/<name>`; it does not add a file to the production manifest. In the
normal fingerprinted mode, an unhashed name returns 404.

Create the asset directory before the app starts.

## Options

The options are the `staticAssets` section's keys besides `dir`:

| Option | Default | Behavior |
|--------|---------|----------|
| `urlPrefix` | `"/assets"` | Owns requests beneath this URL prefix, including missing files. Do not put controller routes there. |
| `cacheControl` | `"public, max-age=31536000, immutable"` | Header string, or in code a `func(string relativePath): string` called after successful file resolution. |
| `fingerprint` | `true` | Index content-hashed URLs at setup. Set false if another build tool supplies versioned names. |
| `dev` | `false` | Use logical URLs and read current files without rebuilding a manifest. |
| `precompressed` | `false` | Negotiate existing neighboring gzip sidecars. |
| `middleware` | `true` | Run the app's before/after middleware for asset requests. |

The cache callback receives the requested path relative to `urlPrefix`, such
as `app-b697f407.css`, including its hash when that URL was requested.

`dev` and `fingerprint: false` do not change the cache header. For editable,
unversioned files, set an appropriate policy explicitly:

<!-- doctest:file config/services.yaml -->
```yaml
staticAssets:
  dir: public
  dev: true
  cacheControl: no-cache
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

let client = gebweb.TestClient(gebweb.app([], {"docs": false}));
io.println(client.get("/assets/app.css").headers["Cache-Control"]);
io.writeText("public/app.css", "body { color: red; }");
io.println(client.get("/assets/app.css").text());
```

```text
no-cache
body { color: red; }
```

This reads an edited output file immediately. It does not compile TypeScript
or Sass, and it does not change the template reload policy.

## Middleware

Assets run the app's before middleware in registration order, stopping at the
first response, then its after middleware in reverse order. Login gates, rate
limits and WAF checks therefore also cover CSS and JavaScript. For a public
asset directory, a login gate can explicitly allow its prefix:

<!-- doctest:file config/services.yaml -->
```yaml
staticAssets:
  dir: public
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

let app = gebweb.app([], {"docs": false});
gebweb.before(app, func(gebweb.Request request): any {
    if (request.path().startsWith("/assets/")) {
        return null;
    }
    return gebweb.html("Sign in", 401);
});
gebweb.use(app, func(gebweb.Request request, gebweb.Response response): gebweb.Response {
    return response.withHeader("X-Asset-Policy", "applied");
});
let client = gebweb.TestClient(app);
io.println(client.get("/private").status);
io.println(client.get("/assets/missing.css").status);
io.println(client.get("/assets/missing.css").headers["X-Asset-Policy"]);
```

```text
401
404
applied
```

Set `middleware: false` to bypass those app middleware chains for assets. That
also bypasses their security headers, rate limits and WAF checks. Request
lifecycle hooks still apply. Middleware registered directly on the underlying
stdlib router does not apply to assets. See [Middleware](09-middleware.md).

## File delivery and containment

Both indexing and delivery resolve symlinks and require the target to remain
inside the configured public root. Paths that escape the configured root return
404, including a previously indexed symlink retargeted outside the root.
Delivery uses the checked canonical path.

Dotfiles and dot-directories are never assets, in any mode (dev,
`fingerprint: false` or fingerprinted): a path with a segment starting with
`.`, such as `.env`, `.git/config` or `css/.cache/a.css`, is not indexed and
returns 404, as does a symlink whose target is one. Serve `/.well-known/`
files from a route instead. Keep the directory tree owned by a
trusted deployment account: path checks are not filesystem isolation against
an attacker replacing files or directories while files are being opened.

The manifest is a URL index, not a snapshot of file bytes. Keep production
files immutable throughout a deployment; changing bytes under an old hashed
URL breaks its cache contract. Deploy a new application instance with its new
asset set, and retain old URLs at your proxy/CDN if old pages need them. An
unresolved root needs application setup again after it becomes available.

Only GET and HEAD are accepted; other methods return 405 with `Allow: GET,
HEAD`. Known MIME types include CSS, JavaScript, HTML, JSON, text, SVG, PNG,
JPEG, GIF, WebP, ICO, WOFF, WOFF2 and TTF. Unknown extensions, including XML,
use `application/octet-stream`.

The HTTP server streams files and handles HEAD, byte ranges and conditional
requests. `TestClient` buffers the file for assertions; use a real HTTP server
test to verify transport behavior such as an empty HEAD body or a 206 range.

## Precompressed files

Generate `app.css.gz` after `app.css` during the build, then deploy both.
Enable `precompressed` to serve the sidecar when the client accepts gzip:

<!-- doctest:file config/services.yaml -->
```yaml
staticAssets:
  dir: public
  fingerprint: false
  cacheControl: no-cache
  precompressed: true
```

<!-- doctest:run -->
```gb
import bytes;
import compress;
import gebweb;
import io;

let original = bytes.fromString("body { color: navy; }");
io.writeBytes("public/app.css", original);
io.writeBytes("public/app.css.gz", compress.gzip(original));
let client = gebweb.TestClient(gebweb.app([], {"docs": false}));
let packed = client.request("GET", "/assets/app.css", null, {"Accept-Encoding": "gzip"});
io.println(packed.headers["Content-Encoding"]);
io.println(packed.headers["Content-Type"]);
io.println(packed.headers["Vary"]);
io.println(compress.gunzip(packed.body as bytes).toString());
let plain = client.request("GET", "/assets/app.css", null, {"Accept-Encoding": "gzip;q=0, *;q=1"});
io.println(plain.headers["Content-Encoding"]);
```

```text
gzip
text/css
Accept-Encoding
body { color: navy; }
null
```

Both variants send `Vary: Accept-Encoding`; gzip retains the source MIME type.
Missing, stale or out-of-root sidecars fall back to the original. On disk,
freshness uses file modification times. Bundled sidecars do not use extraction
times for freshness. This option streams prepared files; it does not compress
files during a request or configure response compression middleware.

## Build pipeline and bundling

`gebweb build` can compile assets and embed them with templates. Configure
`geblang.yaml` at the project root:

```yaml
name: myapp
source: src
assets:
  sourceDir: assets
  outDir: build/assets
  entryPoints:
    - app.ts
    - app.scss
  templatesDir: templates
  publicDir: public
```

| Field | Default | Meaning |
|-------|---------|---------|
| `sourceDir` | No implicit directory | Entry-point paths are relative to this directory. |
| `outDir` | Required when compiling entry points | Destination for compiled files; embedded when present. |
| `entryPoints` | Empty | Files to compile. Empty means no compilation. |
| `templatesDir` | `templates` | Templates to stage and embed when present. |
| `publicDir` | `public` | Additional files to embed unchanged when present. |

What happens to each kind of file:

- **JavaScript, JSX, TypeScript and TSX** entries are bundled and minified by
  esbuild into `outDir/<basename>.js`.
- **CSS** is bundled and minified into `<basename>.css`.
- **Sass** entries require `sass` or `dart-sass` on PATH, then their CSS is
  minified.
- **HTML templates** are minified in a staging copy; the originals are left
  alone. A template whose view tags minification would change, for example a
  loop of options in a `<select>` or a condition inside an HTML tag, is embedded
  as written. Quotes around attribute values are always kept, and so are the
  `<html>`, `<head>` and `<body>` tags and every end tag, such as `</body>` and
  `</li>`.
- **Other template files** are copied.

Output uses the entry's basename, so give entries distinct output names.

`--no-minify` disables asset and template minification. `--no-sass` permits
skipping Sass when no compiler is installed; an installed compiler still runs.
Without the flag, missing Sass tooling fails a build that has Sass entries.
Without an `assets` block, existing default `templates` and `public`
directories can still be embedded.

Serve the compiled output, not the source directory:

```yaml
views:
  dir: templates
staticAssets:
  dir: build/assets
```

The same paths work from source and in a built binary, where the framework
resolves embedded resources through `sys.bundleDir()`. `gebweb dev` compiles
entry points once, unminified; restart it after editing asset sources. Its
source watcher does not rebuild CSS/TypeScript when those files change. See
[CLI](15-cli.md) and [Configuration and deployment](37-deployment.md).

## Configuration

The `staticAssets` section mounts the pipeline at startup; `dir` is required
and the other keys are the [options](#options) above, except a `cacheControl`
callable, which is code-only:

```yaml
staticAssets:
  dir: public
  urlPrefix: /assets
```

In code, `gebweb.useStaticAssets(app, dir, opts)` takes the same options and
replaces the section; `gebweb doctor` reports the overridden section. Assets and
views may be set up in either order: `useViews` after `useStaticAssets` keeps
the `asset()` helper. See
[Feature sections](29b-configuration-sections.md#feature-sections).

## Reference

The `gebweb.assets` module exposes:

| API | Result |
|-----|--------|
| `newConfig(sourceDir, opts)` | Creates a configuration and builds its production manifest. |
| `assetUrl(cfg, logical)` | Looks up the hashed URL, with a logical-URL fallback for missing names. |
| `serveAsset(cfg, request)` | Handles a request dictionary and returns a response/file marker. |
| `makeAssetHandler(cfg)` | Returns a callable wrapping `serveAsset`; it does not export a manifest file. |

Prefer `useStaticAssets` for an application: it connects routing and view
filters. Use `newConfig` when integrating the lower-level helpers; constructing
`AssetConfig` directly does not build a production manifest.
