# Bans and the abuse guard

<!-- doctest:strict -->
<!-- docsite:split-from 27a-waf.md -->

A ban refuses every request from one client for a while. The
[WAF](27a-waf.md) can ban clients whose requests it keeps blocking, and the
**abuse guard** bans clients that probe for files and admin panels no real client
asks for. This page covers both, and how to list, lift and share bans.

| You want to | See |
|---|---|
| Ban scanners that look for `/.env` or `/wp-admin` | [The abuse guard](#the-abuse-guard) |
| Ban clients the WAF keeps blocking | [Bans](#bans) |
| Ban attackers while the WAF only logs | [Burst bans](#burst-bans) |
| Run code when a client is banned | [Reacting to a ban](#reacting-to-a-ban) |
| List bans, lift one, or ban a client by hand | [Manage bans](#manage-bans) |
| Make a ban count on every server | [Sharing bans between instances](#sharing-bans-between-instances) |
| Refuse banned clients before they send a request | [Connection-level rejection](#connection-level-rejection) |
| Keep a proxy or a shared address from being banned | [Client identity](27a-waf.md#client-identity) |
| Look up an abuse guard option | [Abuse guard options](#abuse-guard-options) |

Set `trustedProxies` before you turn bans on behind a proxy, or the first ban
refuses every client; see [Client identity](27a-waf.md#client-identity).

## The abuse guard

Credential scanners and exploit bots request paths no real client asks for.
The abuse guard bans a client after repeated probes, before routing. An empty
`abuseGuard: {}` section in `config/services.yaml` turns it on; see
[Configuration](27a-waf.md#configuration). This example installs it in code and
bans on the first probe:

<!-- doctest:run -->
```gb
import gebweb;
import io;

@Controller("/")
class HomeController {
    @Get("")
    func home(): string {
        return "welcome";
    }
}

let app = gebweb.app();
gebweb.before(app, gebweb.abuseGuard({"threshold": 1, "banSeconds": 3600}));
let client = gebweb.TestClient(app);
io.println(client.get("/").status);
io.println(client.get("/.env").status);
io.println(client.get("/").status);
```

Output:

```text
200
403
403
```

The probe for `/.env` banned the client, so its next ordinary request was
refused too. The guard is independent of the WAF's signatures, so install both
to catch probes and payloads.

By default a client is banned after 3 probes within 10 minutes, for an hour;
`threshold`, `windowSeconds` and `banSeconds` change that (see
[Abuse guard options](#abuse-guard-options)). Probe windows and bans are timed
on the process's monotonic clock, or the Redis server's clock with the Redis
ban store, so a system clock adjustment cannot shorten or extend them.

When a ban starts the guard writes one line to its `logger`, such as
`[abuseGuard] ban ip=203.0.113.9 path=/.env probes=3 seconds=3600`; the section
and `gebweb.useAbuseGuard` use the app logger at `warn`, and
`gebweb.abuseGuard(opts)` logs nothing without a `logger`. Probes below the
threshold are not logged. To run code when a ban starts, see
[Reacting to a ban](#reacting-to-a-ban).

### What counts as a probe

The [built-in list](#built-in-probe-paths) covers credential files, VCS
directories, `/.env`, admin panels such as `/wp-admin` and `/phpmyadmin`, path
traversal and similar; `badPaths` adds to it. Paths are matched
case-insensitively:

| Path | Probe? |
|---|---|
| `/.env`, `/app/.env`, `/.env.local`, `/wp-config.php.bak` | Yes |
| `/.envelope`, `/docs/.env-guide` | No |

- **Segment boundaries.** A probe must start where a path segment starts and end
  at a `/`, a `.` or the end of the path. `match: "substring"` matches a probe
  anywhere in the path instead, as earlier releases did.
- **Encoded paths.** The guard checks both the path and the path as the client
  sent it, decoded once, so `/static/..%2f.env` counts even though the server
  resolved it away.
- **`..` segments.** Any `..` segment is a probe, also at the end of the path or
  behind several layers of encoding, as it is for the WAF.

### Requests started by another page

A request the browser marks as a subresource load never counts as a probe, so
a third-party page that embeds a probe URL, such as
`<img src="https://your.app/.env">`, cannot get its visitors banned:

- It counts as a subresource load when it has `Sec-Fetch-Mode: no-cors` and
  a `Sec-Fetch-Dest` of `image`, `script`, `style`, `font`, `audio`, `video`,
  `track` or `embed`. The client sets those headers, so a scanner that sends
  both is not counted either.
- A path sent with a plain `..` segment, or one written `%2e%2e`, always
  counts, because browsers resolve those before sending a request.
- A request with one of those destinations in any other mode, such as
  `cors`, or without `Sec-Fetch-Mode` counts, and so does a probe marked
  `Sec-Fetch-Site: cross-site` with any other destination.
- Subresource requests from an already banned client are still refused.

### Abuse guard options

| Option | Default | Meaning |
|--------|---------|---------|
| `threshold` | `3` | Probes within the window that trigger a ban. |
| `windowSeconds` | `600` | Probes older than this stop counting. |
| `banSeconds` | `3600` | Ban length. |
| `badPaths` | `[]` | More probe paths to treat the same way. |
| `match` | `"segment"` | `"segment"` matches on segment boundaries; `"substring"` matches anywhere. |
| `allowIps` | `[]` | Addresses and CIDR ranges never banned. With a custom `keyFn`, other entries match keys exactly. |
| `keyFn` | client IP | Identity to ban on; IPv6 is banned per /64. An empty key is never banned. |
| `logger` | none; the app logger in a section or `useAbuseGuard` | `func(string line): void` receiving one line when a ban starts; its errors are ignored. |
| `onBan` | none | `func(string key, dict<string, any> ban): void`, or with only the key, called when a client is banned; see [Reacting to a ban](#reacting-to-a-ban). |
| `blocklist` | none | A `net.IpSet` that bans are also added to. |
| `bans` | private | The app: keep bans in its registry, shared with the WAF. |
| `message` | `"forbidden"` | The 403 `detail`. |

An unknown option, a value of the wrong type or range, or a malformed
`allowIps` entry raises `ValueError` when `gebweb.abuseGuard` is called.

The `abuseGuard` section also takes `enabled`, `priority`, `blocklist: true` and
`hooks`; see [Section-only keys and hooks](27a-waf.md#section-only-keys-and-hooks).

## Bans

The WAF's `ban` option turns repeated blocking into a ban: each blocked request
adds one offence, and `threshold` offences within `windowSeconds` refuse the
client for `banSeconds`.

The WAF examples on this page pass options in code, through a small module that
builds an app with a `/search` route; the same keys work in the `waf` section:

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

This in-process test uses the TestClient's loopback address and no sleeps:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import waf_app;

let app = waf_app.build({
    "ban": {"threshold": 2, "banSeconds": 60},
    "logger": func(string line): void {},
});
let client = gebweb.TestClient(app);
io.println(client.get("/search?q=1+OR+1%3D1").status);
io.println(client.get("/search?q=1+OR+1%3D1").status);
io.println(client.get("/search?q=ordinary").status);
```

```text
403
403
403
```

- Offences older than `windowSeconds` stop counting.
- `log` and `count` matches do not add offences; a [burst ban](#burst-bans)
  counts those too.
- Without `bans`, ban state belongs to this middleware instance and disappears
  on restart; see [Manage bans](#manage-bans).
- IPv6 identities use a /64 ban key by default; a custom `keyFn` uses its
  returned key directly.

### Burst bans

A scanner can send hundreds of attacks while the WAF is in `log` mode, where
nothing is refused. `burst` inside `ban` bans a client that matches near-certain
rules many times in a short window, whatever action those rules have. It is off
unless given:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import waf_app;

let app = waf_app.build({
    "mode": "log",
    "ban": {"burst": {"threshold": 3, "banSeconds": [900, 3600, 86400]}},
    "logger": func(string line): void {},
});
let client = gebweb.TestClient(app);
for (i in 1..3) {
    io.println(client.get("/a/..%2f..%2fetc").status);
}
io.println(client.get("/search?q=ordinary").status);
```

```text
404
404
403
403
```

- On a served app the HTTP server refuses single-encoded traversal such as
  `/a/..%2fetc` with 400 before the WAF, so such requests never count; see
  [how the path checks interact with the server](27a-waf.md#protocol-checks).
- A request counts once however many rules it matches. The defaults are 20
  requests in 60 seconds.
- By default only `pathTraversal`, `encodedTraversal`, `nullByte` and
  `controlChars` count. `rules` replaces that list with any built-in or custom
  rule names. Content rules such as `sqli` can match ordinary text, so watch
  them in `log` mode before listing them.
- `banSeconds` is one length or a list. With a list, each further burst uses
  the next length and stays at the last; the default is 15 minutes, an hour,
  then a day. A client counts as a repeat offender for the longest length plus
  seven days, and `unban` clears its history.
- The request that starts the ban gets 403 and the log line
  `[waf] ban ip=203.0.113.9 rule=encodedTraversal burst=20 seconds=900`. The
  registry entry has the reason `burst`.
- Clients that share an address, such as an office network, are counted and
  banned together. Keep the threshold above what a few people could cause.

`burst` can be the only key in `ban`, or sit beside `threshold` and
`banSeconds`; when one request would start both bans, the longer one applies.

### Reacting to a ban

Both guards take `onBan`, which is called once when a request starts a ban:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import waf_app;

let app = waf_app.build({
    "ban": {"threshold": 2, "banSeconds": 900},
    "onBan": func(string key, dict<string, any> ban): void {
        io.println("${key} ${ban["rule"]} ${ban["path"]} ${ban["count"]} ${ban["seconds"]}");
    },
    "logger": func(string line): void {},
});
let client = gebweb.TestClient(app);
client.get("/search?q=1+OR+1%3D1");
client.get("/search?q=1+OR+1%3D1");
```

```text
127.0.0.1 sqli /search 2 900
```

| Key of `ban` | Holds |
|--------------|-------|
| `guard` | `waf` or `abuseGuard`. |
| `rule` | The WAF rule of the last match; `probe` for the abuse guard. |
| `reason` | `offences`, or `burst` for a [burst ban](#burst-bans). |
| `path` | The path of the request that started the ban. |
| `count` | The matches or probes that led to it. |
| `seconds` | How long the ban lasts. |

- A callback with one parameter gets only the key.
- The callback runs before the response, and an error in it fails the request; the
  client stays banned.
- In configuration, `hooks.onBan` names a class that implements
  `gebweb.BanDetailHook`, or `gebweb.BanHook` for the key alone.
- A ban added with `gebweb.bans(app).ban` or `gebweb bans ban` does not call it. The
  `gebweb.ban` [event](#manage-bans) reports those too.

### Connection-level rejection

A banned client still connects and sends a request before it gets its 403. To
have the server refuse the connection itself, share a blocklist with it. In
configuration, `blocklist: true` does so; in code, pass the same `net.ipSet()` to
both:

<!-- doctest:fragment context=app -->
```gb
let blocklist = net.ipSet();
gebweb.before(
    app,
    gebweb.waf({
        "ban": {"threshold": 3, "banSeconds": 900},
        "blocklist": blocklist,
    })
);
gebweb.cli(app, {"name": "support", "server": {"ipBlocklist": blocklist}});
```

Keys that are not valid IPs/CIDRs cannot enter that blocklist. The server's
blocklist operates before WAF middleware: a WAF allowlist cannot override an
address already rejected by the server.

With [metrics](32-health-checks.md#metrics) on, `gebweb_connections_dropped_total`
counts what the server refused this way.

## Manage bans

Guards that share the app's registry refuse each other's bans, and code can list
and lift them. Guards installed by their sections share it already. In code, give
the WAF and the abuse guard `"bans": app`:

<!-- doctest:run -->
```gb
/** @allowUnusedImports */
import gebweb;
import io;
import waf_app;

let app = gebweb.app();
gebweb.before(
    app,
    gebweb.waf({
        "ban": {"threshold": 1, "banSeconds": 60},
        "bans": app,
        "logger": func(string line): void {},
    })
);
let client = gebweb.TestClient(app);
client.get("/search?q=1+OR+1%3D1");
for (entry in gebweb.bans(app).list()) {
    io.println("${entry["key"]} ${entry["guard"]} ${entry["rule"]} ${entry["expiresIn"]}");
}
io.println(client.get("/search?q=chairs").status);
gebweb.bans(app).unban("127.0.0.1");
io.println(client.get("/search?q=chairs").status);
```

```text
127.0.0.1 waf sqli 60
403
200
```

A key banned by either guard is then refused by both, while each guard still
counts offences against its own `threshold`. `gebweb.bans(app)` returns the
registry:

| Method | Does |
|--------|------|
| `list()` | Active bans, sorted by key. |
| `get(key)` | One ban, or `null`. |
| `ban(key, seconds, reason = "")` | Bans a key by hand and returns the entry. |
| `unban(key)` | Lifts a ban, clears the key's offence counts and removes it from the attached blocklists; `false` when the key was not banned. |

An entry is a dict with `key`, `guard` (`waf`, `abuseGuard` or `manual`),
`rule`, `reason`, `hits` (the offences that started it) and `expiresIn`
(seconds left). `ban`, `get` and `unban` turn an IPv6 address into the /64 key
the guards use, so `unban("2001:db8:1:2::a")` lifts the ban on its network;
other keys are used as given.

With an [event bus](19-events.md), every ban publishes `gebweb.ban` with
`key`, `guard`, `rule`, `reason` and `until` (Unix seconds), and every lifted
ban publishes `gebweb.unban` with `key`, `guard`, `rule` and `reason`.

## Sharing bans between instances

By default the registry keeps bans in memory, per process. To share them
between instances, keep them in Redis with the `bans` section:

```yaml
bans:
  driver: redis          # memory (default) or redis
  syncSeconds: 30        # how often each instance resyncs its blocklists
  prefix: "gebweb:bans:"
```

The Redis driver uses the default client of the
[`redis` section](29c-backend-sections.md#redis-clients) unless the section names
another with `client`, or gives its own `address`. `gebweb.useBans(app, store,
opts)` sets the store in code, including your own `BanStore` implementation.

- **Clocks.** Windows and expiry follow the Redis server's clock, so instances
  agree on them.
- **Taking effect.** The guards read the store on every request, so a ban or
  unban takes effect everywhere at once. Each instance resyncs the connection
  blocklists attached to its registry every `syncSeconds`, so those follow
  within that time.
- **When Redis is down.** If Redis cannot be reached, the guards let requests
  through and log the error rather than failing them; `ban`, `unban` and `list`
  raise it.

With a shared store, [`gebweb bans`](15-cli.md#gebweb-bans-listbanunban)
lists, adds and lifts bans from a shell:

    $ gebweb bans ban 203.0.113.9 --seconds 3600 --reason "abuse report"
    banned 203.0.113.9 for 3600s
    $ gebweb bans list
    KEY          GUARD   RULE  HITS  SECONDS LEFT  REASON
    203.0.113.9  manual        0     3600          abuse report
    $ gebweb bans unban 203.0.113.9
    unbanned 203.0.113.9

## Built-in probe paths

Abuse guard probe paths, matched case-insensitively:

`.aws/credentials`, `.git-credentials`, `.s3cfg`, `.netrc`, `.boto`, `.npmrc`,
`.dockercfg`, `.pgpass`, `id_rsa`, `/.ssh/`, `/.git/`, `/.svn/`, `/.env`,
`wp-config.php`, `/wp-admin`, `/wp-login`, `/phpmyadmin`, `/pma/`,
`/server-status`, `/actuator/`, `/cgi-bin/`, `/etc/passwd`, `/proc/self`,
`/manager/html`, `../`, `..%2f`, `%2e%2e`.