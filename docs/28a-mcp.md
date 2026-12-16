# MCP servers

<!-- doctest:strict -->

`gebweb.useMcp` serves a [Model Context Protocol](https://modelcontextprotocol.io)
server from a Gebweb application, so AI clients can call its tools, read its
resources and fetch its prompts over HTTP. The server itself is built with the
Geblang `mcp` module; Gebweb mounts it as an ordinary route, so the request
passes through the application's middleware, security headers, WAF, rate
limits, admission control and authentication like any other.

## A first endpoint

A provider class builds the server. The container constructs it at startup,
after `config/services.yaml` is applied, so its constructor takes services and
its methods can be the tools. The `auth` section checks API keys sent as
bearer tokens:

<!-- doctest:file config/services.yaml -->
```yaml
auth:
  user: Member
  apiKey:
    resolver: MemberKeys
    bearer: true
logger:
  level: warn
```

<!-- doctest:run -->
```gb
import gebweb;
import http;
import io;
import mcp;

class Member {
    string name;
    list<string> roles;

    func Member(string name, list<string> roles) {
        this.name = name;
        this.roles = roles;
    }
}

@Service
class Inventory {
    func count(string item): int {
        return item.length();
    }
}

class StockMcp implements gebweb.McpProvider {
    Inventory inventory;

    func StockMcp(Inventory inventory) {
        this.inventory = inventory;
    }

    /**
     * How many of an item are in stock.
     * @param item The item name.
     */
    func stock(string item): int {
        return this.inventory.count(item);
    }

    /** Who is calling. */
    func whoami(mcp.Context ctx): string {
        return (ctx.auth as Member).name;
    }

    func server(): mcp.Server {
        return mcp.server({"name": "stock"}).tool(this.stock).tool(this.whoami);
    }
}

class MemberKeys implements gebweb.ApiKeyResolver {
    func findByKey(string key): ?any {
        return key == "ada-key" ? Member("ada", ["agent"]) : null;
    }
}

let app = gebweb.app([], {"docs": false});
gebweb.useMcp(app, StockMcp);

let server = gebweb.listen(app, "127.0.0.1:0");
let client = mcp.connect({"url": "http://${http.serverAddr(server)}/mcp", "token": "ada-key"});
io.println(client.callTool("stock", {"item": "teapot"})["structuredContent"]);
io.println(client.callTool("whoami")["content"][0]["text"]);
client.close();
gebweb.shutdown(app);
```

```text
6
ada
```

A tool takes `mcp.Context` to see the request; `ctx.auth` is the signed-in
user the application's authenticators returned. The Geblang manual's MCP
chapter describes tools, resources, prompts, results and the request context.

`gebweb.useMcp(app, provider, opts)` also accepts a ready `mcp.Server` when the
tools need no services. An application can mount several endpoints on
different paths.

## Authentication

An endpoint requires authentication unless `auth` is `false`. The caller
sends a bearer token (`Authorization: Bearer ...`), which is what MCP clients
send, and the application's authenticators check it: an API key authenticator
with `bearer: true`, or a JWT authenticator. A request without a valid token
gets `401` with a `WWW-Authenticate: Bearer` challenge. When an endpoint
requires authentication and the application has none configured, startup
fails with a message naming the endpoint.

`roles` restricts the endpoint to users holding at least one of the listed
roles, read by the application's role extractor; other authenticated callers
get `403`.

An MCP session belongs to the user that opened it. A later request in the
session must authenticate as an equal user value, so return a user whose
fields do not change between requests, such as one built from stored data.

OAuth-capable MCP clients can discover where to get a token when the endpoint
publishes protected-resource metadata (RFC 9728). Set `resourceMetadata`; the
metadata is served at `/.well-known/oauth-protected-resource/<path>` and named
in each `401` challenge. Issuing tokens is the authorization server's job; the
application verifies them with its JWT authenticator:

<!-- doctest:fragment context=mcp -->
```gb
gebweb.useMcp(app, mcp.server({"name": "stock"}), {
    "roles": ["agent"],
    "resourceMetadata": {"authorization_servers": ["https://auth.example.com"]},
});
```

`auth: false` serves any caller. Keep such an endpoint on a private network.

## Hosts and origins

The endpoint answers only requests whose `Host` is a loopback address unless
`allowedHosts` lists the host names it serves, which protects a local server
from DNS rebinding. A browser `Origin` must match the host or be listed in
`allowedOrigins`. A deployed endpoint therefore names its public host:

<!-- doctest:fragment context=mcp -->
```gb
gebweb.useMcp(app, mcp.server({"name": "stock"}), {
    "path": "/agent",
    "allowedHosts": ["api.example.com"],
});
```

## Configuration

The `mcp` section of `config/services.yaml` mounts one endpoint; `provider`
names an imported class implementing `gebweb.McpProvider`, checked when the
configuration loads:

<!-- doctest:file config/services.yaml -->
```yaml
mcp:
  provider: StockMcp
  path: /mcp
  roles: [agent]
  allowedHosts: ["%env(MCP_HOST)%"]
```

| Option | Default | Meaning |
|--------|---------|---------|
| `path` | `/mcp` | The fixed path the endpoint is mounted at. |
| `auth` | `true` | Require an authenticated caller. |
| `roles` | none | Users must hold at least one of these roles. |
| `allowedHosts` | loopback only | Host names the endpoint answers. |
| `allowedOrigins` | the host's own origin | Browser origins allowed to call it. |
| `sessionTtlMs` | `3600000` | How long an idle session lives. |
| `maxSessions` | `10000` | The most open sessions. |
| `resourceMetadata` | none | OAuth protected-resource metadata to publish. |

The endpoint answers `POST` and `DELETE`; other methods get `405`.

## Reference

| Function | Purpose |
|----------|---------|
| `gebweb.useMcp(app, provider, opts = {})` | Mount an MCP endpoint; `provider` is an `mcp.Server` or a class implementing `McpProvider`. |
| `gebweb.McpProvider` | Interface with `func server(): mcp.Server`, built by the container. |
