# Custom WAF rules

<!-- doctest:strict -->
<!-- docsite:split-from 27a-waf.md -->

The [WAF](27a-waf.md) comes with signature sets for common attacks. This page
shows how to add your own: patterns for text your application should never
receive, and functions that decide about the whole request.

| You want to | See |
|---|---|
| Refuse requests that contain certain text | [Custom signature sets](#custom-signature-sets) |
| Refuse requests by a rule a pattern cannot express | [Custom checks](#custom-checks) |
| Add rules to a WAF set up in `config/services.yaml` | [Rule sets and checks in configuration](#rule-sets-and-checks-in-configuration) |
| See what the built-in sets match | [Appendix: built-in lists](#appendix-built-in-lists) |
| Choose which inputs a set reads | [Choose what each set inspects](27e-waf-tuning.md#choose-what-each-set-inspects) |
| Log a new rule before it blocks | [Actions](27a-waf.md#actions-block-log-and-count) |

The examples pass the WAF its options in code, through a small module that builds
an app with a `/search` route:

<!-- doctest:file waf_app.gb -->
```gb
import gebweb;

@Controller("/search")
class WafSearch {
    @Get("")
    func search(string q): dict<string, any> {
        return {"query": q};
    }
}

export func build(dict<string, any> opts): gebweb.GebwebApp {
    let app = gebweb.app();
    gebweb.before(app, gebweb.waf(opts));
    return app;
}
```

<a id="custom-rule-sets-and-checks"></a>

## Custom signature sets

`ruleSets` adds named sets of regex patterns for content your application
should never receive:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import waf_app;

let app = waf_app.build({
    "ruleSets": {"secrets": ["(?i)aws_secret_access_key", "(?i)-----BEGIN [A-Z ]*PRIVATE KEY"]},
    "onBlock": func(any request, dict<string, any> hit): void {
        io.println("${hit["rule"]} in ${hit["target"]}");
    },
    "logger": func(string line): void {},
});
let client = gebweb.TestClient(app);
io.println(client.get("/search?q=aws_secret_access_key%3Dabc").status);
io.println(client.get("/search?q=1+OR+1%3D1").status);
io.println(client.get("/search?q=garden+chairs").status);
```

```text
secrets in query
403
sqli in query
403
200
```

Custom sets are compiled into the same scanner as the built-in sets, so they:

- decode input [the same way](27a-waf.md#signatures-and-decoding);
- scan `query`, `body` and `cookies` unless `targets` says otherwise;
- are selected by `rules` and scoped by `exclusions`;
- are reported under their own name.

Each name must differ from the built-in set names and every check name, and
each value must be a non-empty list of patterns. A name that collides, a
pattern that does not compile (the message names the set and the pattern) or
a value of the wrong shape raises `ValueError` during construction.

## Custom checks

`customChecks` adds named callables for decisions a pattern cannot express,
such as a suspended tenant or a header combination. Each receives the request
and returns `null` to pass, or reports a match:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import waf_app;

let suspended = ["globex"];
let app = waf_app.build({
    "customChecks": {
        "suspendedTenant": func(any request): any {
            let tenant = request.header("X-Tenant");
            if (tenant != null && suspended.contains(tenant as string)) {
                return {"target": "header", "value": tenant};
            }
            return null;
        },
        "quota": func(any request): any {
            if (request.header("X-Plan") == "metered") {
                throw RuntimeError("quota service unavailable");
            }
            return null;
        },
    },
    "onBlock": func(any request, dict<string, any> hit): void {
        io.println("${hit["rule"]} ${hit["target"]}");
    },
    "logger": func(string line): void {
        if (line.contains(" failed: ")) {
            io.println(line);
        }
    },
});
let client = gebweb.TestClient(app);
io.println(client.request("GET", "/search?q=chairs", null, {"X-Tenant": "acme"}).status);
io.println(client.request("GET", "/search?q=chairs", null, {"X-Tenant": "globex"}).status);
io.println(client.request("GET", "/search?q=chairs", null, {"X-Plan": "metered"}).status);
```

```text
200
suspendedTenant header
403
[waf] check quota failed: RuntimeError: quota service unavailable
quota checkError
403
```

**What a check returns.** A match is a string (the hit's `value`) or a dict with
optional `target`, `field` and `value` keys, reported under the check's name. A string
result is reported with target `custom`, as is a dict without a `target`. Values
are truncated to 200 characters. The hit's `match` is the value too, and is
[hidden](27a-waf.md#trial-rules-and-collect-diagnostics) when `field` names a secret.

**When checks run.** After the built-in checks and signatures, in declaration
order. A match that blocks the request stops there, so later checks do not run;
after a match that only logs or counts, they do. Checks run synchronously on
every request that reaches them, so keep them cheap and bounded.

**Checks fail closed.** A check that throws, or returns anything other than
`null`, a string or a dict, is a match with target `checkError`: the logger
receives `[waf] check NAME failed: ...` with the error class and message, then
the usual match line, and in block mode the request gets 403. A broken check
therefore cannot silently open the WAF. A `checkError` match does not count
toward a ban, so a failing dependency does not ban every client. In log mode
the request continues, as for any other match.

**Names** follow the same rules as custom sets: they must not collide with a
built-in or custom set name or a built-in check name, and each value must be
callable, or construction raises `ValueError`.

## Rule sets and checks in configuration

The `waf` section takes `ruleSets` as the option does. A check is code, so the
section's `checks` maps a name to a class implementing `gebweb.WafCheck`, built
through DI; [Configuration](27a-waf.md#configuration) has an example.

With the WAF installed by its section, code can also add to it before startup:

- `gebweb.wafRuleSet(app, name, patterns)` adds a signature set;
- `gebweb.wafCheck(app, name, fn)` adds a check.

The section's `rules`, `actions` and `scopes` may name them.

## Appendix: built-in lists

`sqli` (SQL injection):

- `(?i)\bunion\b\s+\bselect\b` - `UNION` followed by `SELECT`.
- `(?i)\bor\b\s+1\s*=\s*1` - the `OR 1=1` tautology.
- `(?i)';\s*--` - a quote and semicolon followed by a SQL comment.
- `(?i)\bsleep\s*\(` - a `sleep(` call, used for time-based probing.
- `(?i)\bxp_cmdshell\b` - the SQL Server command-shell procedure.
- `(?i)\bdrop\b\s+\btable\b` - `DROP TABLE`.
- `(?i);\s*(drop|union|select|insert|update|delete)\b` - a stacked statement
  after a semicolon.

`xss` (script injection):

- `(?i)<script\b` - a `<script` tag.
- `(?i)javascript:` - a `javascript:` URL.
- `(?i)\bon(error|load|click|mouseover|focus)\s*=` - the `onerror`, `onload`,
  `onclick`, `onmouseover` and `onfocus` event-handler attributes.
- `(?i)<iframe\b` - an `<iframe` tag.
- `(?i)<svg[^>]*\bon\w+\s*=` - an `<svg` tag with any `on...` attribute.
- `(?i)document\.cookie` - a read of `document.cookie`.

`rce` (shell and command execution):

- `(?i);\s*(cat|ls|wget|curl|bash|sh|nc|ncat|chmod)\b` - a semicolon followed
  by a common shell command.
- `\$\([^)]*\)` - `$(...)` command substitution.
- `(?i)\|\s*(sh|bash)\b` - a pipe into `sh` or `bash`.
- `(?i)/bin/(sh|bash)\b` - a path to `/bin/sh` or `/bin/bash`.
- `(?i)\b(system|exec|passthru|popen)\s*\(` - a `system(`, `exec(`,
  `passthru(` or `popen(` call.

`traversal` (path traversal in content):

- `\.\./` - `../`.
- `\.\.\\` - `..\`.
- `(?i)%2e%2e` - an encoded dot pair.
- `(?i)/etc/passwd` - the Unix password file.
- `(?i)/proc/self` - the Linux process self-inspection tree.
- `(?i)file://` - a `file://` URL.

The paths that the abuse guard treats as probes are listed under
[Built-in probe paths](27d-bans-abuse-guard.md#built-in-probe-paths).
