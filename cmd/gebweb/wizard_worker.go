package main

import (
	"fmt"
	"strings"
)

const defaultOpsAddress = "127.0.0.1:9090"

// completeWorker gives a worker something to run when --with names no work source.
func completeWorker(opts *newOptions) {
	s := opts.services
	if !s.on("jobs") && !s.on("scheduler") && !s.on("broker") {
		s["jobs"] = ""
	}
}

func workerFiles(opts newOptions) map[string]string {
	ns := opts.namespace
	files := map[string]string{
		"config/services.yaml": workerServicesContent(opts),
		"README.md":            workerReadme(opts),
		"tests/ops_test.gb":    nsSource(ns, workerOpsTest(opts)),
	}
	if opts.auth == "token" {
		files["src/ops/metrics_token.gb"] = nsSource(ns, metricsTokenSource)
	}
	return files
}

func workerServicesContent(opts newOptions) string {
	var b strings.Builder
	b.WriteString("## Each section turns a framework feature on; see Configuration in the\n")
	b.WriteString("## Gebweb manual. The database URL comes from DATABASE_URL.\n")
	b.WriteString(databaseSection(opts))
	b.WriteString("requestContext: {}\n")
	b.WriteString("\n## The ops listener (OPS_ADDRESS): /healthz, /readyz and Prometheus text at /metrics.\n")
	b.WriteString("health: {}\nmetrics:\n  path: /metrics\n")
	if opts.auth == "token" {
		b.WriteString("  token: \"%ops.token%\"\n")
	} else {
		b.WriteString("  ## Outside dev and test, only these addresses may read /metrics.\n")
		b.WriteString(proxyAllowIpsNote("  "))
		b.WriteString("  allowIps: [\"127.0.0.1\"]\n")
	}
	b.WriteString(serviceSections(opts))
	b.WriteString("parameters:\n")
	fmt.Fprintf(&b, "  ops.address: \"%%env(OPS_ADDRESS:-%s)%%\"\n", defaultOpsAddress)
	if opts.auth == "token" {
		b.WriteString("  ops.token: \"%env(OPS_TOKEN)%\"\n")
	}
	return b.String()
}

func workerTypeSource(opts newOptions) string {
	imports := "import gebweb;\nimport log;\n"
	logger := "    gebweb.useLogger(app, log.stderr());\n"
	if opts.services.on("logging") {
		imports = "import gebweb;\n"
		logger = ""
	}
	argv := ""
	if !opts.services.on("jobs") {
		argv = "    list<string> argv = args;\n    if (!args.contains(\"--messaging-only\")) {\n        argv = [\"--messaging-only\", ...args];\n    }\n"
	}
	return `/** The worker; health and metrics listen on ops.address while it runs. */
module @NS@.worker;
import @NS@.app as application;
` + imports + `
export func main(list<string> args): int {
    let app = application.build();
` + logger + argv + `    gebweb.listen(app, gebweb.getParameter(app, "ops.address") as string);
    try {
        return gebweb.workerCli(app, ` + map[bool]string{true: "args", false: "argv"}[argv == ""] + `);
    } finally {
        gebweb.shutdown(app);
    }
}
`
}

const metricsTokenSource = `module @NS@.ops.metrics_token;
import crypt;
import gebweb;

/** Requires the ops token on /metrics; the probes stay open for the orchestrator. */
@Middleware({"name": "metricsToken"})
export class MetricsToken implements gebweb.RequestMiddleware {
    string digest;

    func MetricsToken(@Param("ops.token") string token) {
        if (token.isEmpty()) {
            throw ValueError("ops.token is empty; set OPS_TOKEN");
        }
        this.digest = crypt.sha256(token);
    }

    func handle(gebweb.Request request): ?gebweb.Response {
        if (request.path() != "/metrics") {
            return null;
        }
        string header = request.header("Authorization") ?? "";
        if (header.startsWith("Bearer ") && crypt.sha256(header.substring(7)) == this.digest) {
            return null;
        }
        return gebweb.Response("unauthorized", 401).withHeader("WWW-Authenticate", "Bearer");
    }
}
`

func workerOpsTest(opts newOptions) string {
	metrics := `    @test
    func metricsAreServed(): void {
        let response = gebweb.TestClient(this.app).get("/metrics");

        response.assertStatus(200);
        this.assertContains(response.text(), "# TYPE");
    }
`
	if opts.auth == "token" {
		metrics = `    @test
    func metricsNeedTheOpsToken(): void {
        let client = gebweb.TestClient(this.app);

        let anonymous = client.get("/metrics");
        let wrong = client.request("GET", "/metrics", null, {"Authorization": "Bearer nope"});
        let right = client.request("GET", "/metrics", null, {
            "Authorization": "Bearer " + (sys.getenv("OPS_TOKEN") as string),
        });

        anonymous.assertStatus(401);
        wrong.assertStatus(401);
        right.assertStatus(200);
        this.assertContains(right.text(), "# TYPE");
    }
`
	}
	imports := "import @NS@.tests.support.test_app as test_app;\nimport gebweb;\n"
	if opts.auth == "token" {
		imports += "import sys;\n"
	}
	return imports + `import test;

class OpsTest extends test.Test {
    gebweb.GebwebApp app;

    func setUp(): void {
        this.app = test_app.build();
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func probesAnswer(): void {
        let client = gebweb.TestClient(this.app);

        client.get("/healthz").assertStatus(200);
        client.get("/readyz").assertStatus(200);
    }

` + metrics + `}
`
}

const widgetJobSource = `module @NS@.background.widget_job;
import @NS@.storage.widget_repository as widget_repository;
import gebweb;
import log;

@Tag("job.handler")
export class WidgetJob {
    gebweb.GebwebApp app;
    widget_repository.WidgetRepository widgets;

    func WidgetJob(gebweb.GebwebApp app, widget_repository.WidgetRepository widgets) {
        this.app = app;
        this.widgets = widgets;
    }

    @Job("widget.process", unique: "$payload.id")
    func handle(gebweb.Job job): void {
        any id = job.payload["id"];
        if (!(id instanceof int)) {
            throw ValueError("widget.process needs an integer id");
        }
        let widget = this.widgets.find(id as int);
        if (widget == null) {
            throw ValueError("no widget ${id}");
        }
        log.info(gebweb.logger(this.app), "widget processed", {"id": id});
    }
}
`

const widgetJobTestSource = `import @NS@.tests.support.test_app as test_app;
import gebweb;
import gebweb.jobs as jobs;
import test;

class JobsTest extends test.Test {
    gebweb.GebwebApp app;

    func setUp(): void {
        this.app = test_app.build();
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    func stats(): dict<string, any> {
        return jobs.stats(this.app.jobConfig as jobs.JobConfig);
    }

    @test
    func aQueuedWidgetIsProcessed(): void {
        gebweb.connection(this.app).exec("INSERT INTO widgets (name) VALUES ('first')");
        gebweb.enqueue(this.app, "widget.process", {"id": 1});

        gebweb.runWorker(this.app, {"drainOnce": true});

        this.assertEquals(1, this.stats()["completed"]);
    }

    @test
    func aMissingWidgetFailsTheAttempt(): void {
        gebweb.enqueue(this.app, "widget.process", {"id": 99});

        gebweb.runWorker(this.app, {"drainOnce": true});

        this.assertEquals(0, this.stats()["completed"]);
    }
}
`

const workerEventsTestSource = `import @NS@.background.event_handler as event_handler;
import @NS@.tests.support.test_app as test_app;
import gebweb;
import test;

class EventsTest extends test.Test {
    gebweb.GebwebApp app;

    func setUp(): void {
        this.app = test_app.build();
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    @test
    func theHandlerAcceptsANamedEventAndRejectsOthers(): void {
        let handler = gebweb.resolve(this.app, event_handler.EventHandler) as event_handler.EventHandler;

        handler.handle({"body": '{"name":"signup"}'});
        this.assertThrows(func(): void {
            handler.handle({"body": "[]"});
        }, "events messages must be JSON objects");
    }
}
`

func workerReadme(opts newOptions) string {
	var b strings.Builder
	ns := opts.namespace
	fmt.Fprintf(&b, "# %s\n\nA Gebweb background worker (database: %s). It serves no public HTTP;\nhealth and metrics listen on a private ops address.\n\n", opts.name, opts.db)
	b.WriteString("## Install dependencies\n\n    geblang install\n\n")
	b.WriteString("## Configure\n\nconfig/services.yaml turns the framework features on. The environment wins over\nthe files: the process, then .env.local, then .env. DATABASE_URL names the\ndatabase; with GEBWEB_ENV=test, .env.test replaces .env.local.\n\n")
	b.WriteString("Copy .env.example to .env for local development. In production, set the\nvariables in the real environment.\n\n")
	b.WriteString("## Prepare the database\n\n    gebweb migrate up\n\n")
	b.WriteString("## Run\n\n    gebweb worker --entry " + ns + ".worker\n\n")
	if opts.services.on("jobs") && opts.services.on("broker") {
		b.WriteString("The message handlers run in their own process:\n\n    gebweb worker --entry " + ns + ".worker --messaging-only\n\n")
	}
	b.WriteString("Another app queues work with `gebweb.enqueue(app, \"widget.process\", {\"id\": id})`\nagainst the same database; any number of workers can run at once.\n\n")
	fmt.Fprintf(&b, "## Ops\n\nOPS_ADDRESS (default %s) serves /healthz, /readyz and /metrics.\n", defaultOpsAddress)
	if opts.auth == "token" {
		b.WriteString("/metrics needs `Authorization: Bearer $OPS_TOKEN`; the probes stay open.\n")
	} else {
		b.WriteString("Anything that reaches the address can read them, so keep it on a private\ninterface.\n")
	}
	b.WriteString("\n")
	b.WriteString(servicesReadme(opts))
	b.WriteString("## Layout\n\n`src/worker.gb` is the entry point and `src/app.gb` builds the app; import every\nmodule that discovery should load from `src/app.gb`. Jobs, scheduled tasks and\nmessage handlers live in `src/background/`.\n\n")
	b.WriteString("## Test\n\n    geblang test tests/\n    geblang test --runtime=evaluator tests/\n\n")
	if opts.ci {
		b.WriteString("CI (.github/workflows/ci.yml) runs the same check and both test runs on every\npush and pull request.\n\n")
	}
	b.WriteString("## Build\n\n    gebweb build --entry src/worker.gb --out build/worker\n")
	if opts.docker {
		b.WriteString("\n## Run with Docker\n\n    gebweb build --entry src/worker.gb --out build/worker\n")
		if opts.db == "sqlite" {
			b.WriteString("    DATABASE_URL=sqlite:./var/data/app.db gebweb migrate up\n")
		} else {
			b.WriteString("    docker compose up -d db\n    gebweb migrate up\n")
		}
		fmt.Fprintf(&b, "    docker compose up --build\n\nThe ops port is published on %s only.\n", defaultOpsAddress)
	}
	return b.String()
}
