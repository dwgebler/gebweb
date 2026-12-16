package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func scaffoldStdioProject(opts newOptions) error {
	ns := opts.namespace
	files := map[string]string{
		"geblang.yaml":         fmt.Sprintf("name: %s\nversion: 0.1.0\nsource: src\n", ns),
		".gitignore":           "/build/\n.env\n",
		"README.md":            stdioReadme(opts),
		"src/main.gb":          nsSource(ns, stdioMainSource),
		"src/server.gb":        nsSource(ns, stdioServerSource),
		"tests/server_test.gb": nsSource(ns, stdioTestSource),
	}
	if opts.ci {
		files[".github/workflows/ci.yml"] = ciContent(opts)
	}
	if opts.docker {
		files["Dockerfile"] = stdioDockerfile
		files[".dockerignore"] = ".git\n.env\n.env.*\n"
	}
	for rel, content := range files {
		path := filepath.Join(opts.name, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			return err
		}
	}
	return nil
}

const stdioMainSource = `module @NS@.main;
import @NS@.server as server;

export func main(list<string> args): int {
    server.build().serveStdio();
    return 0;
}
`

const stdioServerSource = `module @NS@.server;
import mcp;
import sys;

/** Count the words in a piece of text. */
func countWords(string text): int {
    return text.split(" ").filter((string word) => !word.trim().isEmpty()).length();
}

/** What this server is and which environment it runs in. */
func about(): dict<string, any> {
    return {"name": "@NS@", "environment": sys.getenv("APP_ENV") ?? "development"};
}

/** Ask for a plain-language explanation of a topic. */
func explain(string topic): string {
    return "Explain ${topic} in plain language, in at most three short paragraphs.";
}

/** The server: one tool, one resource and one prompt. Standard output carries the protocol. */
export func build(): mcp.Server {
    return mcp.server({"name": "@NS@", "version": "0.1.0"})
        .tool(countWords)
        .resource("about://server", about, {"name": "About", "description": "This server"})
        .prompt(explain);
}
`

const stdioTestSource = `import @NS@.server as server;
import mcp;
import test;

class ServerTest extends test.Test {
    mcp.Client client;

    func setUp(): void {
        this.client = mcp.connectTo(server.build());
    }

    func tearDown(): void {
        this.client.close();
    }

    @test
    func theToolCountsWords(): void {
        let result = this.client.callTool("countWords", {"text": "  one two   three "});

        this.assertEquals(3, result["structuredContent"]);
    }

    @test
    func listsTheToolResourceAndPrompt(): void {
        let tools = this.client.tools().map((any t) => t["name"]);
        let resources = this.client.resources().map((any r) => r["uri"]);
        let prompts = this.client.prompts().map((any p) => p["name"]);

        this.assertEquals(["countWords"], tools);
        this.assertEquals(["about://server"], resources);
        this.assertEquals(["explain"], prompts);
    }

    @test
    func thePromptNamesTheTopic(): void {
        let filled = this.client.getPrompt("explain", {"topic": "MCP"});

        this.assertContains(filled["messages"][0]["content"]["text"] as string, "Explain MCP");
    }
}
`

// stdioDockerfile packages the binary built on the host; clients run the image with docker run -i.
const stdioDockerfile = `FROM gcr.io/distroless/base-debian12
COPY build/server /server
COPY build/server.NOTICES.txt /server.NOTICES.txt
ENTRYPOINT ["/server"]
`

func stdioReadme(opts newOptions) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\nAn MCP server over stdio, written in Geblang. `src/server.gb` defines the\n`countWords` tool, the `about://server` resource and the `explain` prompt.\n\n", opts.name)
	b.WriteString("## Develop\n\n```sh\ngeblang install\ngeblang test tests/\ngeblang test --runtime=evaluator tests/\n```\n\n")
	fmt.Fprintf(&b, "## Build\n\n```sh\ngeblang build --entry %s.main --out build/server\n```\n\n", opts.namespace)
	fmt.Fprintf(&b, "## Connect a client\n\nDesktop AI applications start the server themselves. Point one at the built\nbinary with an absolute path:\n\n```json\n{\"mcpServers\": {\"%s\": {\"command\": \"/path/to/%s/build/server\"}}}\n```\n\n", opts.name, opts.name)
	if opts.docker {
		fmt.Fprintf(&b, "Or build the image (`docker build -t %s .` after `geblang build`) and run it:\n\n```json\n{\"mcpServers\": {\"%s\": {\"command\": \"docker\", \"args\": [\"run\", \"-i\", \"--rm\", \"%s\"]}}}\n```\n\n", opts.name, opts.name, opts.name)
	}
	b.WriteString("Standard output carries the protocol, so the server must not print to it;\n`io.println` goes to standard error while it runs.\n\n")
	b.WriteString("## Secrets\n\nPass secrets as environment variables in the client's configuration (`\"env\":\n{\"API_TOKEN\": \"...\"}`) and read them with `sys.getenv`; never commit them.\n")
	return b.String()
}
