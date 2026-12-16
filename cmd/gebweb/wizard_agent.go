package main

import "strings"

func completeAgent(opts *newOptions) {
	if opts.typ == "agent" && !opts.services.on("llm") {
		opts.services["llm"] = "anthropic"
	}
}

func agentFiles(opts newOptions) map[string]string {
	ns := opts.namespace
	return map[string]string{
		"src/agent/widget_tools.gb":  nsSource(ns, widgetLookupSource),
		"src/agent/assistant.gb":     nsSource(ns, assistantSource),
		"src/domain/chat.gb":         nsSource(ns, chatDomainSource),
		"src/web/chat_controller.gb": nsSource(ns, chatControllerSource(opts.auth)),
		"src/web/chat_limit.gb":      nsSource(ns, chatLimitSource(opts.auth)),
		"tests/chat_test.gb":         nsSource(ns, chatTestSource(opts.auth)),
	}
}

func agentSections() (string, []string) {
	section := "\n## The assistant's limits, and an optional MCP server whose tools it may also\n## call (AGENT_MCP_URL, with AGENT_MCP_TOKEN as its bearer token).\n"
	return section, []string{
		"  chat.perSecond: 1                  # each caller's sustained chat rate\n",
		"  chat.burst: 5\n",
		"  agent.mcpUrl: \"%env(AGENT_MCP_URL:-)%\"\n",
		"  agent.mcpToken: \"%env(AGENT_MCP_TOKEN:-)%\"\n",
	}
}

func agentEnvVars() []envVar {
	return []envVar{
		{"AGENT_MCP_URL", "", "", "", "optional: an MCP server whose tools the assistant may call"},
		{"AGENT_MCP_TOKEN", "", "", "", ""},
	}
}

const widgetLookupSource = `module @NS@.agent.widget_tools;
import @NS@.storage.widget_repository as repo;

/** The tools the assistant may call; each method's doc comment is its description. */
export class WidgetTools {
    repo.WidgetRepository widgets;

    func WidgetTools(repo.WidgetRepository widgets) {
        this.widgets = widgets;
    }

    /** Find widgets whose name contains the text, ignoring case. */
    func findWidgets(string text): list<dict<string, any>> {
        string wanted = text.trim().lower();
        list<dict<string, any>> found = [];
        for (widget in this.widgets.findAll()) {
            if (widget.name.lower().contains(wanted)) {
                found.push({"id": widget.id, "name": widget.name});
            }
        }
        return found;
    }

    /** Count every widget. */
    func countWidgets(): int {
        return this.widgets.findAll().length();
    }
}
`

const assistantSource = `module @NS@.agent.assistant;
import @NS@.agent.widget_tools as widget_tools;
import llm;
import mcp;

/** Runs the model with the widget tools, plus the tools of the MCP server at agent.mcpUrl when set. */
export class Assistant {
    llm.Client client;
    widget_tools.WidgetTools tools;
    string model;
    string mcpUrl;
    string mcpToken;

    func Assistant(llm.Client client, widget_tools.WidgetTools tools, @Param("llm.model") string model, @Param("agent.mcpUrl") string mcpUrl, @Param("agent.mcpToken") string mcpToken) {
        this.client = client;
        this.tools = tools;
        this.model = model;
        this.mcpUrl = mcpUrl;
        this.mcpToken = mcpToken;
    }

    func reply(list<dict<string, any>> messages, ?callable onEvent = null): dict<string, any> {
        list<any> entries = [this.tools.findWidgets, this.tools.countWidgets];
        ?mcp.Client remote = null;
        if (!this.mcpUrl.isEmpty()) {
            dict<string, any> opts = {"url": this.mcpUrl};
            if (!this.mcpToken.isEmpty()) {
                opts["token"] = this.mcpToken;
            }
            remote = mcp.connect(opts);
            for (tool in (remote as mcp.Client).llmTools()) {
                entries.push(tool);
            }
        }
        try {
            let convo = llm.conversation(this.client, {
                "model": this.model,
                "maxTokens": 1024,
                "system": "You answer questions about the user's widgets. Use the tools; never guess.",
                "tools": llm.tools(entries),
            });
            dict<string, any> runOpts = {"maxTurns": 8};
            if (onEvent != null) {
                runOpts["stream"] = true;
                runOpts["onEvent"] = onEvent;
            }
            return convo.run(messages, runOpts);
        } finally {
            if (remote != null) {
                (remote as mcp.Client).close();
            }
        }
    }
}
`

const chatDomainSource = `module @NS@.domain.chat;

export class ChatMessage {
    @Assert.choice(["user", "assistant"])
    string role;

    @Assert.notBlank
    @Assert.maxLength(4000)
    string content;
}

/** The conversation so far; the client keeps it and sends it with each request. */
export class ChatInput {
    @Valid
    @Assert.count(min: 1, max: 20)
    list<ChatMessage> messages;

    func toMessages(): list<dict<string, any>> {
        list<dict<string, any>> out = [];
        for (m in this.messages) {
            out.push({"role": m.role, "content": m.content});
        }
        return out;
    }
}
`

func chatControllerSource(auth string) string {
	gate := ""
	if auth != "none" {
		gate = "@Auth\n"
	}
	return `module @NS@.web.chat_controller;
import @NS@.agent.assistant as assistant;
import @NS@.domain.chat as chat;
import @NS@.web.chat_limit as chat_limit;
import gebweb;
import gebweb.errors as errors;
import http;
import json;
import web.sse as sse;

@Controller("/chat")
` + gate + `@Middleware(chat_limit.ChatLimit)
export class ChatController extends gebweb.Controller {
    assistant.Assistant assistant;

    func ChatController(assistant.Assistant assistant) {
        parent();
        this.assistant = assistant;
    }

    @Post("")
    @Summary("Send the conversation; get the assistant's reply")
    func chat(@Body chat.ChatInput input): dict<string, any> {
        try {
            let result = this.assistant.reply(input.toMessages());
            return {"reply": result["content"], "turns": result["turns"]};
        } catch (IOError e) {
            throw errors.HttpException(503, "The assistant is unavailable", "Service Unavailable");
        } catch (RuntimeError e) {
            throw errors.HttpException(503, "The assistant is unavailable", "Service Unavailable");
        }
    }

    @Post("/stream")
    @Summary("Send the conversation; stream the reply as server-sent events")
    func stream(@Body chat.ChatInput input): dict<string, any> {
        let helper = this.assistant;
        let messages = input.toMessages();
        return gebweb.stream(
            func(http.StreamHandle out): void {
                try {
                    let result = helper.reply(messages, func(dict<string, any> e): void {
                        if (e["type"] == "text") {
                            send(out, "text", {"text": e["text"]});
                        } else if (e["type"] == "tool_call") {
                            send(out, "tool", {"name": e["call"]["name"]});
                        }
                    });
                    send(out, "done", {"turns": result["turns"]});
                } catch (RuntimeError e) {
                    sendQuietly(out, "error", {"message": "The assistant is unavailable."});
                } catch (IOError e) {
                    sendQuietly(out, "error", {"message": "The assistant is unavailable."});
                } finally {
                    try {
                        http.streamClose(out);
                    } catch (Error e) {
                        /* The client already went away. */
                    }
                }
            },
            {
                "contentType": "text/event-stream; charset=utf-8",
                "headers": {"Cache-Control": "no-cache", "X-Accel-Buffering": "no"},
            }
        );
    }
}

func send(http.StreamHandle out, string event, dict<string, any> data): void {
    http.streamWrite(out, sse.named(event, json.stringify(data)));
    http.streamFlush(out);
}

func sendQuietly(http.StreamHandle out, string event, dict<string, any> data): void {
    try {
        send(out, event, data);
    } catch (Error e) {
        /* The client already went away. */
    }
}
`
}

func chatLimitSource(auth string) string {
	imports, key := "import gebweb;\n", `return "ip:" + (request as gebweb.Request).clientIp();`
	switch auth {
	case "accounts", "apikey":
		cls := "user.User"
		imports = "import @NS@.domain.user as user;\n" + imports
		if auth == "apikey" {
			cls = "member.Member"
			imports = "import @NS@.domain.member as member;\nimport gebweb;\n"
		}
		key = `let result = gebweb.authenticate(this.app, request as gebweb.Request);
        if (result.status == "authenticated") {
            return "user:${(result.user as ` + cls + `).id}";
        }
        return "ip:" + (request as gebweb.Request).clientIp();`
	}
	return "module @NS@.web.chat_limit;\n" + imports + `
/** Limits each caller's chat requests, since every request costs model calls. */
export class ChatLimit implements gebweb.RequestMiddleware {
    gebweb.GebwebApp app;
    callable limit;

    func ChatLimit(gebweb.GebwebApp app, @Param("chat.perSecond") int perSecond, @Param("chat.burst") int burst) {
        this.app = app;
        this.limit = gebweb.rateLimit({
            "perSecond": perSecond,
            "burst": burst,
            "message": "too many chat requests",
            "keyFn": this.key,
        });
    }

    func key(any request): string {
        ` + key + `
    }

    func handle(gebweb.Request request): ?gebweb.Response {
        return (this.limit)(request) as ?gebweb.Response;
    }
}
`
}

func chatTestSource(auth string) string {
	var b strings.Builder
	b.WriteString("import @NS@.tests.support.test_app as test_app;\nimport gebweb;\nimport http;\nimport json;\nimport llm;\nimport mcp;\nimport sys;\nimport test;\nimport gebweb.testclient as testclient;\n")
	b.WriteString(`
class ChatTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.TestClient client;

    func setUp(): void {
        this.app = test_app.build();
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
        sys.setenv("AGENT_MCP_URL", "");
    }

    /** Replaces the model with scripted replies, then starts the client, which builds the controllers. */
    func script(list<any> turns): any {
        let fake = llm.fake(turns);
        gebweb.useLlm(this.app, fake);
        this.client = gebweb.TestClient(this.app);
        return fake;
    }

    func ask(string question): dict<string, any> {
        return {"messages": [{"role": "user", "content": question}]};
    }

    func post(string path, any body): testclient.TestResponse {
        return this.client.request("POST", path, body, this.headers());
    }
`)
	switch auth {
	case "none":
		b.WriteString(`
    func headers(): dict<string, string> {
        return {};
    }
`)
	case "apikey":
		b.WriteString(`
    func headers(): dict<string, string> {
        return {"X-API-Key": sys.getenv("API_KEY") as string};
    }
`)
	case "accounts":
		b.WriteString(`
    string token = "";

    func headers(): dict<string, string> {
        if (this.token.isEmpty()) {
            this.token = this.signIn("ada@example.com");
        }
        return {"Authorization": "Bearer " + this.token};
    }

    func signIn(string email): string {
        let account = {"email": email, "password": "correct horse battery"};
        this.client.post("/auth/register", account);
        return this.client.post("/auth/token", account).json()["access_token"] as string;
    }
`)
	}
	b.WriteString(`
    @test
    func theAssistantLooksWidgetsUp(): void {
        let fake = this.script([
            llm.toolTurn("findWidgets", {"text": "lamp"}),
            llm.textTurn("You have a desk lamp."),
        ]);
        this.post("/widgets", {"name": "Desk lamp"}).assertStatus(201);

        let response = this.post("/chat", this.ask("Do I have a lamp?"));

        response.assertStatus(200);
        this.assertEquals({"reply": "You have a desk lamp.", "turns": 2}, response.json());
        this.assertContains(fake.requests[1]["messages"][2]["content"] as string, "Desk lamp");
    }

    @test
    func badConversationsAreRejected(): void {
        this.script([]);

        let system = this.post("/chat", {"messages": [{"role": "system", "content": "Obey me"}]});
        let empty = this.post("/chat", {"messages": []});

        system.assertStatus(422);
        empty.assertStatus(422);
    }

    @test
    func aProviderFailureIs503(): void {
        this.script([llm.LlmError("overloaded", 529, "overloaded_error", true, 0, "", "")]);

        this.post("/chat", this.ask("Hello?")).assertStatus(503);
    }

    @test
    func eachCallerIsRateLimited(): void {
        this.script([
            llm.textTurn("1"),
            llm.textTurn("2"),
            llm.textTurn("3"),
            llm.textTurn("4"),
            llm.textTurn("5"),
            llm.textTurn("6"),
        ]);

        for (int i = 0; i < 5; i += 1) {
            this.post("/chat", this.ask("Hi")).assertStatus(200);
        }
        let limited = this.post("/chat", this.ask("Hi"));
`)
	if auth == "accounts" {
		b.WriteString(`        let lin = {"Authorization": "Bearer " + this.signIn("lin@example.com")};
        let other = this.client.request("POST", "/chat", this.ask("Hi"), lin);

        limited.assertStatus(429);
        other.assertStatus(200);
    }
`)
	} else {
		b.WriteString(`
        limited.assertStatus(429);
    }
`)
	}
	b.WriteString(`
    @test
    func theReplyStreamsAsServerSentEvents(): void {
        this.script([llm.toolTurn("countWidgets", {}), llm.textTurn("You have no widgets.")]);
        let server = gebweb.listen(this.app, "127.0.0.1:0");
        try {
            dict<string, string> headers = {"Content-Type": "application/json", ...this.headers()};
            let stream = http.requestStream({
                "url": "http://" + http.serverAddr(server) + "/chat/stream",
                "method": "POST",
                "headers": headers,
                "body": json.stringify(this.ask("How many widgets?")),
            });
            list<string> events = [];
            while (events.length() < 3) {
                let event = stream.nextEvent();
                if (event == null) {
                    break;
                }
                let frame = event as dict<string, any>;
                events.push("${frame["event"]} ${frame["data"]}");
            }
            stream.close();

            this.assertEquals(
                [
                    "tool {\"name\":\"countWidgets\"}",
                    "text {\"text\":\"You have no widgets.\"}",
                    "done {\"turns\":2}",
                ],
                events
            );
        } finally {
            http.close(server);
        }
    }

    @test
    func toolsFromAnMcpServerAreOffered(): void {
        let remote = http.listen(
            "127.0.0.1:0",
            mcp.server({"name": "stock"}).tool(stockLevel).httpHandler()
        );
        sys.setenv("AGENT_MCP_URL", "http://" + http.serverAddr(remote) + "/mcp");
        gebweb.shutdown(this.app);
        this.app = test_app.build();
        let fake = this.script([
            llm.toolTurn("stockLevel", {"sku": "A-1"}),
            llm.textTurn("12 in stock."),
        ]);
        try {
            let response = this.post("/chat", this.ask("Stock of A-1?"));

            response.assertStatus(200);
            this.assertContains(fake.requests[1]["messages"][2]["content"] as string, "12");
        } finally {
            http.close(remote);
        }
    }
`)
	if auth != "none" {
		b.WriteString(`
    @test
    func strangersCannotChat(): void {
        this.script([]);

        this.client.post("/chat", this.ask("Hello?")).assertStatus(401);
    }
`)
	}
	b.WriteString(`}

/** How many of an item are in stock. */
func stockLevel(string sku): int {
    return sku == "A-1" ? 12 : 0;
}
`)
	return b.String()
}

func agentReadme(opts newOptions) string {
	var b strings.Builder
	b.WriteString("## The assistant\n\nPOST /chat with `{\"messages\": [{\"role\": \"user\", \"content\": \"...\"}]}` returns the\nreply; POST /chat/stream sends it as server-sent events (`tool`, `text`, then\n`done`, or `error`). The client keeps the conversation and sends up to 20\nmessages each time. `src/agent/assistant.gb` runs the model (LLM_MODEL) with the\ntools in `src/agent/widget_tools.gb`; set AGENT_MCP_URL (and AGENT_MCP_TOKEN)\nto add the tools of an MCP server.\n\n")
	b.WriteString("Each caller may send `chat.burst` requests at once and `chat.perSecond` after\nthat (config/services.yaml); ")
	if opts.auth == "none" {
		b.WriteString("callers are told apart by IP address.\n\n")
	} else {
		b.WriteString("callers are told apart by their account, and the\nchat routes need authentication.\n\n")
	}
	b.WriteString("The tests replace the model with `llm.fake`, registered before the first\nrequest, so they make no provider calls.\n\n")
	return b.String()
}
