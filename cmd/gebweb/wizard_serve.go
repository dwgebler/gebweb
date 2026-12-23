package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func scaffoldServeProject(opts newOptions) error {
	ns := opts.namespace
	files := map[string]string{
		"geblang.yaml":                   manifestContent(opts),
		".gitignore":                     "/build/\n.env\n",
		"README.md":                      serveReadme(opts),
		"src/main.gb":                    nsSource(ns, serveMainSource),
		"src/web/hello_controller.gb":    nsSource(ns, serveControllerSource),
		"tests/hello_controller_test.gb": nsSource(ns, serveTestSource),
	}
	if opts.ci {
		files[".github/workflows/ci.yml"] = ciContent(opts)
	}
	if opts.docker {
		files["Dockerfile"] = serveDockerfile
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

const serveMainSource = `/** Entry for geblang serve: the app's dispatcher, listen options and shutdown. */
import @NS@.web.hello_controller as hello;
import gebweb;

let app = gebweb.app([hello.HelloController]);

export let handle = gebweb.serveHandler(app);

export func serverOptions(): dict<string, any> {
    return gebweb.serveOptions(app);
}

export func shutdown(): void {
    gebweb.stopServing(app);
}
`

const serveControllerSource = `module @NS@.web.hello_controller;
import gebweb;
import http;

@Controller("")
export class HelloController extends gebweb.Controller {
    @Get("/")
    @Summary("Greeting")
    func index(): http.Response {
        return this.text("Hello from Gebweb");
    }

    @Get("/hello/{name}")
    @Summary("Greet someone by name")
    func hello(string name): dict<string, any> {
        return {"greeting": "Hello, ${name}"};
    }
}
`

const serveTestSource = `import @NS@.web.hello_controller as hello;
import gebweb;
import test;

class HelloControllerTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient client;

    func setUp(): void {
        this.app = gebweb.app([hello.HelloController]);
        this.client = gebweb.TestClient(this.app);
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func indexGreets(): void {
        let response = this.client.get("/");

        response.assertStatus(200);
        this.assertEquals("Hello from Gebweb", response.text());
    }

    @test
    func helloGreetsByName(): void {
        let response = this.client.get("/hello/Ada");

        response.assertStatus(200);
        this.assertEquals({"greeting": "Hello, Ada"}, response.json());
    }
}
`

// serveDockerfile packages the server binary built on the host with geblang build --serve.
const serveDockerfile = `FROM gcr.io/distroless/base-debian12
COPY build/app /app
COPY build/app.NOTICES.txt /app.NOTICES.txt
EXPOSE 8080
ENTRYPOINT ["/app"]
CMD ["--host", "0.0.0.0", "--port", "8080"]
`

func serveReadme(opts newOptions) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\nA Gebweb app run with `geblang serve`, which needs Geblang 1.54.0 or later.\n`src/main.gb` exports the request handler, the listen options and the shutdown\nhook; routes live in `src/web/hello_controller.gb`.\n\n", opts.name)
	b.WriteString("## Develop\n\n```sh\ngeblang install\ngeblang serve --dev src/main.gb   # http://127.0.0.1:8080, reloads on change\ngeblang test tests/\ngeblang test --runtime=evaluator tests/\n```\n\n")
	b.WriteString("`geblang serve --help` lists the flags: `--port`, `--host`, HTTPS with\n`--https-port` and a certificate source, `--redirect-https` and `--no-http`.\n\n")
	fmt.Fprintf(&b, "## Build\n\n```sh\ngeblang build --serve --entry %s.main --out build/app\n./build/app --port 8080\n```\n\n", opts.namespace)
	if opts.docker {
		fmt.Fprintf(&b, "Then build and run the image:\n\n```sh\ndocker build -t %s .\ndocker run -p 8080:8080 %s\n```\n", opts.name, opts.name)
	}
	return b.String()
}
