package main

import (
	"fmt"
	"strings"
)

func mcpFiles(opts newOptions) map[string]string {
	ns := opts.namespace
	files := map[string]string{
		"src/mcp/widget_tools.gb": nsSource(ns, widgetToolsSource),
		"tests/mcp_test.gb":       nsSource(ns, mcpTestSource(opts.auth)),
	}
	switch opts.auth {
	case "apikey":
		files["src/domain/member.gb"] = nsSource(ns, memberDomainSource)
		files["src/web/mcp_keys.gb"] = nsSource(ns, mcpKeysSource)
	case "jwt", "oauth":
		files["src/domain/member.gb"] = nsSource(ns, memberDomainSource)
		files["src/web/member_claims.gb"] = nsSource(ns, memberClaimsSource)
	}
	return files
}

func mcpModules(opts newOptions) []string {
	mods := []string{"mcp.widget_tools"}
	switch opts.auth {
	case "apikey":
		mods = append(mods, "web.mcp_keys")
	case "jwt", "oauth":
		mods = append(mods, "web.member_claims")
	}
	return mods
}

// mcpSections writes the auth and mcp sections and the parameters they read.
func mcpSections(opts newOptions) (string, []string) {
	var b strings.Builder
	var params []string
	switch opts.auth {
	case "apikey":
		b.WriteString("\n## MCP clients send MCP_API_KEY as a bearer token.\n")
		b.WriteString("auth:\n  user: Member\n  apiKey:\n    resolver: McpKeys\n    bearer: true\n")
		params = append(params, "  mcp.apiKey: \"%env(MCP_API_KEY)%\"\n")
	case "jwt":
		b.WriteString("\n## MCP clients send a JWT signed with JWT_SECRET as a bearer token.\n")
		fmt.Fprintf(&b, "auth:\n  user: Member\n  jwt:\n    key: \"%%jwt.secret%%\"\n    alg: HS256\n    issuer: %s\n    resolver: MemberClaims\n", opts.namespace)
		params = append(params, "  jwt.secret: \"%env(JWT_SECRET)%\"\n")
	case "oauth":
		b.WriteString("\n## Tokens come from the OAuth authorization server at OAUTH_ISSUER; they are\n## verified with its public key and must name this server (MCP_RESOURCE).\n")
		b.WriteString("auth:\n  user: Member\n  jwt:\n    key: \"%env(OAUTH_PUBLIC_KEY)%\"\n    alg: RS256\n    issuer: \"%env(OAUTH_ISSUER)%\"\n    audience: \"%env(MCP_RESOURCE)%\"\n    resolver: MemberClaims\n")
	}
	b.WriteString("\n## The MCP endpoint; WidgetTools builds the server. Requests to a public host\n## name are refused until it is listed in allowedHosts.\n")
	b.WriteString("mcp:\n  provider: WidgetTools\n  path: /mcp\n")
	switch opts.auth {
	case "none":
		b.WriteString("  auth: false                        # anyone who reaches the port can call the tools\n")
	case "oauth":
		b.WriteString("  resourceMetadata:\n    authorization_servers: [\"%env(OAUTH_ISSUER)%\"]\n")
	}
	b.WriteString("  # allowedHosts: [mcp.example.com]\n")
	return b.String(), params
}

const widgetToolsSource = `module @NS@.mcp.widget_tools;
import @NS@.domain.widget as model;
import @NS@.storage.widget_repository as repo;
import gebweb;
import mcp;

/** The MCP server: widget tools, a resource listing the widgets and a prompt. */
export class WidgetTools implements gebweb.McpProvider {
    repo.WidgetRepository widgets;

    func WidgetTools(repo.WidgetRepository widgets) {
        this.widgets = widgets;
    }

    /** List every widget. */
    func listWidgets(): list<dict<string, any>> {
        list<dict<string, any>> out = [];
        for (widget in this.widgets.findAll()) {
            out.push({"id": widget.id, "name": widget.name});
        }
        return out;
    }

    /** Create a widget with a name of 1 to 100 characters. */
    func createWidget(string name): dict<string, any> {
        string trimmed = name.trim();
        if (trimmed.isEmpty() || trimmed.length() > 100) {
            throw ValueError("name must be 1 to 100 characters");
        }
        let input = model.NewWidget();
        input.name = trimmed;
        let saved = this.widgets.create(input);
        return {"id": saved.id, "name": saved.name};
    }

    /** Ask for a one-sentence description of the named widget. */
    func describeWidget(string name): string {
        return "Write one sentence describing a widget called ${name}.";
    }

    func server(): mcp.Server {
        return mcp.server({"name": "@NS@"})
            .tool(this.listWidgets)
            .tool(this.createWidget)
            .resource("widgets://all", this.listWidgets, {"name": "Widgets", "description": "Every widget"})
            .prompt(this.describeWidget);
    }
}
`

const mcpKeysSource = `module @NS@.web.mcp_keys;
import @NS@.domain.member as member;
import crypt;
import gebweb;

/** Accepts the one configured key; comparing digests keeps the key out of the comparison's timing. */
export class McpKeys implements gebweb.ApiKeyResolver {
    string digest;

    func McpKeys(@Param("mcp.apiKey") string key) {
        if (key.length() < 16) {
            throw ValueError("mcp.apiKey must be at least 16 characters; set MCP_API_KEY");
        }
        this.digest = crypt.sha256(key);
    }

    func findByKey(string key): ?any {
        return crypt.sha256(key) == this.digest ? member.Member("agent", ["agent"]) : null;
    }
}
`

func mcpTestSource(auth string) string {
	var b strings.Builder
	b.WriteString("import @NS@.tests.support.test_app as test_app;\n")
	if auth == "oauth" {
		b.WriteString("import crypt;\n")
	}
	b.WriteString("import gebweb;\nimport http;\nimport mcp;\n")
	if auth != "none" {
		b.WriteString("import sys;\n")
	}
	b.WriteString(`import test;

class McpTest extends test.Test {
    gebweb.GebwebApp app;
    any server;
    string url = "";

    func setUp(): void {
        this.app = test_app.build();
        this.server = gebweb.listen(this.app, "127.0.0.1:0");
        this.url = "http://" + http.serverAddr(this.server) + "/mcp";
    }

    func tearDown(): void {
        http.close(this.server);
        gebweb.shutdown(this.app);
    }
`)
	switch auth {
	case "none":
		b.WriteString(`
    func connect(): mcp.Client {
        return mcp.connect({"url": this.url});
    }
`)
	case "apikey":
		b.WriteString(`
    func connect(): mcp.Client {
        return mcp.connect({"url": this.url, "token": sys.getenv("MCP_API_KEY") as string});
    }
`)
	case "jwt":
		b.WriteString(`
    func connect(): mcp.Client {
        let secret = sys.getenv("JWT_SECRET") as string;
        let claims = {"sub": "agent", "iss": "@NS@"};
        let token = gebweb.jwtIssue(secret, claims, 300, {"alg": "HS256"});
        return mcp.connect({"url": this.url, "token": token});
    }
`)
	case "oauth":
		b.WriteString(`
    /** Stands in for the authorization server, signing with the key test_app generated. */
    func connect(): mcp.Client {
        let claims = {
            "sub": "agent",
            "iss": sys.getenv("OAUTH_ISSUER") as string,
            "aud": sys.getenv("MCP_RESOURCE") as string,
        };
        let key = sys.getenv("OAUTH_TEST_PRIVATE_KEY") as string;
        let token = gebweb.jwtIssue(key, claims, 300, {"alg": "RS256"});
        return mcp.connect({"url": this.url, "token": token});
    }
`)
	}
	b.WriteString(`
    @test
    func toolsCreateAndListWidgets(): void {
        let client = this.connect();

        client.callTool("createWidget", {"name": "Lamp"});
        let listed = client.callTool("listWidgets")["structuredContent"];
        client.close();

        this.assertEquals([{"id": 1, "name": "Lamp"}], listed);
    }

    @test
    func aBlankNameIsAToolError(): void {
        let client = this.connect();

        let result = client.callTool("createWidget", {"name": " "});
        client.close();

        this.assertTrue(result["isError"] as bool);
    }

    @test
    func theResourceAndPromptAreServed(): void {
        let client = this.connect();

        let resource = client.readResource("widgets://all");
        let prompt = client.getPrompt("describeWidget", {"name": "Lamp"});
        client.close();

        this.assertEquals("[]", resource[0]["text"]);
        this.assertContains(prompt["messages"][0]["content"]["text"] as string, "Lamp");
    }
`)
	if auth != "none" {
		b.WriteString(`
    @test
    func callersWithoutATokenAreRefused(): void {
        let response = http.postJson(this.url, {"jsonrpc": "2.0", "id": 1, "method": "ping"});

        this.assertEquals(401, response.status());
        this.assertContains(response.header("WWW-Authenticate") ?? "", "Bearer");
    }
`)
	}
	if auth == "oauth" {
		b.WriteString(`
    @test
    func clientsCanDiscoverTheAuthorizationServer(): void {
        string base = "http://" + http.serverAddr(this.server);

        let metadata = http.get(base + "/.well-known/oauth-protected-resource/mcp").json();
        let stranger = crypt.generateRsaKey(2048);
        let forged = gebweb.jwtIssue(stranger, {"sub": "agent"}, 300, {"alg": "RS256"});
        let refused = http.request(this.url)
            .withMethod("POST")
            .withHeader("Authorization", "Bearer " + forged)
            .withJson({"jsonrpc": "2.0", "id": 1, "method": "ping"})
            .send();

        this.assertEquals([sys.getenv("OAUTH_ISSUER")], metadata["authorization_servers"]);
        this.assertEquals(401, refused.status());
    }
`)
	}
	b.WriteString("}\n")
	return b.String()
}

func mcpEnvVars(opts newOptions, secret func() string) []envVar {
	switch opts.auth {
	case "apikey":
		return []envVar{{"MCP_API_KEY", secret(), "", "test-only-mcp-api-key-do-not-use-in-production", "the key MCP clients send as a bearer token; generate one with: openssl rand -hex 32"}}
	case "oauth":
		resource := fmt.Sprintf("http://localhost:%d/mcp", opts.port)
		return []envVar{
			{"OAUTH_ISSUER", "https://auth.example.com", "https://auth.example.com", "https://auth.test", "the authorization server that issues tokens for this endpoint"},
			{"MCP_RESOURCE", resource, "https://mcp.example.com/mcp", "http://localhost/mcp", "this endpoint's public URL; tokens must name it as their audience"},
			{"OAUTH_PUBLIC_KEY", "", "", "", "the authorization server's RS256 public key (PEM)"},
		}
	}
	return nil
}

func mcpReadme(opts newOptions) string {
	var b strings.Builder
	b.WriteString("## The MCP endpoint\n\nAI clients connect to `/mcp` (Streamable HTTP). `src/mcp/widget_tools.gb`\nbuilds the server: the `listWidgets` and `createWidget` tools, the\n`widgets://all` resource and the `describeWidget` prompt. Requests pass\nthrough the app's middleware, rate limits and authentication like any route.\n\n")
	switch opts.auth {
	case "apikey":
		b.WriteString("Clients send `MCP_API_KEY` as a bearer token. In a client's configuration:\n\n```json\n")
		fmt.Fprintf(&b, "{\"mcpServers\": {\"%s\": {\"url\": \"http://localhost:%d/mcp\",\n  \"headers\": {\"Authorization\": \"Bearer <MCP_API_KEY>\"}}}}\n```\n\n", opts.name, opts.port)
	case "jwt":
		fmt.Fprintf(&b, "Clients send a JWT signed with `JWT_SECRET` (HS256, issuer `%s`) as a bearer\ntoken; `MemberClaims` turns its claims into the caller.\n\n", opts.namespace)
	case "oauth":
		b.WriteString("Clients get a token from the authorization server at `OAUTH_ISSUER`, which\nthey discover from `/.well-known/oauth-protected-resource/mcp` (RFC 9728).\nTokens are RS256 JWTs verified with `OAUTH_PUBLIC_KEY` and must name\n`MCP_RESOURCE` as their audience. Issuing tokens is the authorization\nserver's job, not this app's.\n\n")
	case "none":
		b.WriteString("**Warning:** the endpoint has no authentication, so anyone who can reach\nthe port can call the tools. The server binds to 127.0.0.1; set\n`GEBWEB_HOST` to listen elsewhere only on a network that already restricts\ncallers, or regenerate with `--auth apikey`.\n\n")
		if opts.docker {
			b.WriteString("In compose.yaml the container listens on all its interfaces (`GEBWEB_HOST:\n0.0.0.0`) so the port mapping reaches it, and the port is published on the\nhost's 127.0.0.1 only.\n\n")
		}
	}
	b.WriteString("The endpoint answers only loopback host names until `allowedHosts` in the\n`mcp` section of config/services.yaml lists the public one.\n\n")
	return b.String()
}
