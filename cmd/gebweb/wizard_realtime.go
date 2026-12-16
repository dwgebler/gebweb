package main

import "strings"

func realtimeFiles(opts newOptions) map[string]string {
	ns := opts.namespace
	files := map[string]string{
		"src/web/room_controller.gb": nsSource(ns, roomControllerSource(opts.auth)),
		"tests/room_test.gb":         nsSource(ns, roomTestSource(opts.auth)),
	}
	if opts.auth != "token" {
		files["templates/room.html"] = roomTemplate
		files["assets/room.ts"] = roomClientSource
	}
	if opts.auth == "token" {
		files["src/domain/member.gb"] = nsSource(ns, memberDomainSource)
		files["src/web/member_claims.gb"] = nsSource(ns, memberClaimsSource)
	}
	return files
}

func realtimeModules(opts newOptions) []string {
	mods := []string{"web.room_controller"}
	if opts.auth == "token" {
		mods = append(mods, "web.member_claims")
	}
	return mods
}

func roomControllerSource(auth string) string {
	gate := ""
	if auth != "none" {
		gate = "    @Auth\n"
	}
	page := `    @Get("")
    @Summary("The room page")
` + gate + `    func page(gebweb.Request request): gebweb.Response {
        return this.view(request, "room.html", {"title": "Room"});
    }

`
	exempt := ""
	if auth == "token" {
		page = ""
		exempt = "    @CsrfExempt\n"
	}
	return `module @NS@.web.room_controller;
import @NS@.domain.widget as model;
import @NS@.storage.widget_repository as repo;
import gebweb;
import json;
import web.websocket as ws;

/** One room: chat over a WebSocket, a live SSE feed, and an announcement for each new widget. */
@Controller("/room")
export class RoomController extends gebweb.Controller {
    gebweb.Hub hub;
    repo.WidgetRepository repository;

    func RoomController(gebweb.Hub hub, repo.WidgetRepository repository) {
        parent();
        this.hub = hub;
        this.repository = repository;
    }

` + page + `    @Get("/ws")
    @WebSocket
` + gate + `    func chat(ws.Connection conn): void {
        let sub = this.hub.join(conn);
        try {
            while (true) {
                let text = conn.readText();
                this.hub.broadcastExcept(json.stringify({"type": "chat", "text": text}), sub);
            }
        } catch (IOError e) {
            /* The client disconnected. */
        } finally {
            this.hub.leave(sub);
        }
    }

    @Get("/events")
    @Summary("The room's live feed")
` + gate + `    func events(): dict<string, any> {
        return gebweb.sseHub(this.hub, {"event": "room"});
    }

    @Post("/widgets")
    @Summary("Create a widget and announce it")
` + gate + exempt + `    func create(@Body model.NewWidget input): gebweb.Response {
        let saved = this.repository.create(input);
        this.hub.broadcast(json.stringify({"type": "widget", "id": saved.id, "name": saved.name}));
        return this.created(saved, "/widgets/${saved.id}");
    }
}
`
}

const memberDomainSource = `module @NS@.domain.member;

/** The caller a verified token names. */
export class Member {
    string id;
    list<string> roles;

    func Member(string id, list<string> roles) {
        this.id = id;
        this.roles = roles;
    }
}
`

const memberClaimsSource = `module @NS@.web.member_claims;
import @NS@.domain.member as member;
import gebweb;

/** Turns verified token claims into the member, for the auth section's jwt resolver. */
export class MemberClaims implements gebweb.JwtUserResolver {
    func fromClaims(dict<string, any> claims): ?any {
        any subject = claims.get("sub");
        if (!(subject instanceof string) || (subject as string).isEmpty()) {
            return null;
        }
        return member.Member(subject as string, []);
    }
}
`

const roomTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <title>{{ title }}</title>
  <link rel="stylesheet" href="{{ 'app.css' | asset }}">
</head>
<body>
  <h1>{{ title }}</h1>
  <form id="chat">
    <input name="text" autocomplete="off" placeholder="Say something" required>
    <button>Send</button>
  </form>
  <form id="widget">
    <input name="name" placeholder="New widget" required>
    <button>Create</button>
  </form>
  <ul id="log"></ul>
  <script src="{{ 'room.js' | asset }}"></script>
</body>
</html>
`

const roomClientSource = `const log = document.querySelector<HTMLUListElement>("#log")!;

function show(text: string): void {
  const item = document.createElement("li");
  item.textContent = text;
  log.prepend(item);
}

function describe(raw: string): string {
  const message = JSON.parse(raw);
  return message.type === "widget" ? "New widget: " + message.name : message.text;
}

const scheme = location.protocol === "https:" ? "wss://" : "ws://";
const socket = new WebSocket(scheme + location.host + "/room/ws");
socket.addEventListener("message", (event) => show(describe(event.data)));

const feed = new EventSource("/room/events");
feed.addEventListener("room", (event) => console.debug("feed", (event as MessageEvent).data));

document.querySelector("#chat")!.addEventListener("submit", (event) => {
  event.preventDefault();
  const input = (event.target as HTMLFormElement).elements.namedItem("text") as HTMLInputElement;
  socket.send(input.value);
  show("You: " + input.value);
  input.value = "";
});

function csrfToken(): string {
  const match = document.cookie.match(/(?:^|; )geb_csrf=([^;]+)/);
  return match ? decodeURIComponent(match[1]) : "";
}

document.querySelector("#widget")!.addEventListener("submit", async (event) => {
  event.preventDefault();
  const input = (event.target as HTMLFormElement).elements.namedItem("name") as HTMLInputElement;
  await fetch("/room/widgets", {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-CSRF-Token": csrfToken() },
    body: JSON.stringify({ name: input.value }),
  });
  input.value = "";
});
`

// roomTestSource drives the hub in process and the WebSocket and SSE routes over a real listener.
func roomTestSource(auth string) string {
	var b strings.Builder
	b.WriteString(`import @NS@.tests.support.test_app as test_app;
import gebweb;
import http;
import json;
import sys;
import test;
import web.websocket as ws;
`)
	b.WriteString(`
class Inbox {
    list<string> received = [];

    func sendText(string message): void {
        this.received.push(message);
    }
}

class RoomTest extends test.Test {
    gebweb.GebwebApp app;
    gebweb.Hub hub;

    func setUp(): void {
        this.app = test_app.build();
        this.hub = gebweb.resolve(this.app, gebweb.Hub) as gebweb.Hub;
    }

    func tearDown(): void {
        gebweb.shutdown(this.app);
    }

    func waitForSubscribers(int count): void {
        for (int i = 0; i < 500 && this.hub.size() < count; i += 1) {
            sys.sleep(10);
        }
        this.assertEquals(count, this.hub.size());
    }
`)
	switch auth {
	case "none":
		b.WriteString(`
    func headers(): dict<string, string> {
        return {};
    }

    func create(string name): int {
        return test_app.Visitor(this.app).post("/room/widgets", {"name": name}).status;
    }
`)
	case "session":
		b.WriteString(`
    gebweb.TestClient browser;

    /** Signs a browser up and in; its session cookie also authenticates the WebSocket and SSE requests. */
    func headers(): dict<string, string> {
        if (this.browser == null) {
            this.browser = gebweb.TestClient(this.app, {"cookieJar": true});
            this.browser.get("/signup");
            let account = {"email": "ada@example.com", "password": "correct horse battery"};
            this.submit("/signup", account);
            this.submit("/auth/login", account);
        }
        return {"Cookie": "geb_sid=" + (this.browser.cookie("geb_sid") as string)};
    }

    func submit(string path, dict<string, any> fields): void {
        let body = fields.copy();
        body["_csrf"] = this.browser.cookie("geb_csrf") as string;
        this.browser.form(path, body, {"Accept": "text/html"});
    }

    func create(string name): int {
        this.headers();
        let token = {"X-CSRF-Token": this.browser.cookie("geb_csrf") as string};
        return this.browser.request("POST", "/room/widgets", {"name": name}, token).status;
    }
`)
	case "token":
		b.WriteString(`
    func headers(): dict<string, string> {
        let secret = sys.getenv("JWT_SECRET") as string;
        let claims = {"sub": "ada", "iss": "@NS@"};
        return {"Authorization": "Bearer " + gebweb.jwtIssue(secret, claims, 300, {"alg": "HS256"})};
    }

    func create(string name): int {
        let client = gebweb.TestClient(this.app);
        return client.request("POST", "/room/widgets", {"name": name}, this.headers()).status;
    }
`)
	}
	b.WriteString(`
    @test
    func aNewWidgetIsAnnounced(): void {
        let inbox = Inbox();
        this.hub.join(inbox);

        let status = this.create("Lamp");

        this.assertEquals(201, status);
        this.assertEquals(
            {"type": "widget", "id": 1, "name": "Lamp"},
            json.parse(inbox.received[0])
        );
    }

    @test
    func chatReachesTheOtherSocketsOverARealListener(): void {
        let server = gebweb.listen(this.app, "127.0.0.1:0");
        try {
            string url = "ws://" + http.serverAddr(server) + "/room/ws";
            let ada = ws.connectWithHeaders(url, this.headers());
            let lin = ws.connectWithHeaders(url, this.headers());
            this.waitForSubscribers(2);

            ada.sendText("hello");
            let received = json.parse(lin.readText());
            ada.close();
            lin.close();

            this.assertEquals({"type": "chat", "text": "hello"}, received);
        } finally {
            http.close(server);
        }
    }

    @test
    func theFeedStreamsAnnouncements(): void {
        let server = gebweb.listen(this.app, "127.0.0.1:0");
        try {
            let stream = http.requestStream({
                "url": "http://" + http.serverAddr(server) + "/room/events",
                "headers": this.headers(),
            });
            this.waitForSubscribers(1);

            this.create("Lamp");
            let event = stream.nextEvent() as dict<string, any>;
            stream.close();

            this.assertEquals("room", event["event"]);
            this.assertEquals("Lamp", json.parse(event["data"] as string)["name"]);
        } finally {
            http.close(server);
        }
    }
`)
	if auth != "none" {
		b.WriteString(`
    @test
    func strangersCannotJoin(): void {
        let server = gebweb.listen(this.app, "127.0.0.1:0");
        try {
            string base = http.serverAddr(server);

            let feed = http.get("http://" + base + "/room/events");
            this.assertThrows(func(): void {
                ws.connect("ws://" + base + "/room/ws");
            });

            this.assertEquals(401, feed.status());
            this.assertEquals(0, this.hub.size());
        } finally {
            http.close(server);
        }
    }
`)
	}
	b.WriteString("}\n")
	return b.String()
}

func realtimeReadme(opts newOptions) string {
	var b strings.Builder
	b.WriteString("## The room\n\n")
	if opts.auth != "token" {
		b.WriteString("GET /room is a page that chats over the WebSocket at /room/ws and follows the\nfeed at /room/events (server-sent events). ")
	} else {
		b.WriteString("Clients chat over the WebSocket at /room/ws and follow the feed at /room/events\n(server-sent events). ")
	}
	b.WriteString("POST /room/widgets creates a widget and\nannounces it to everyone in the room. The room is one `gebweb.Hub`, shared by\nevery controller that asks for it.\n\n")
	switch opts.auth {
	case "session":
		b.WriteString("Only signed-in browsers can join: the upgrade and the feed carry the session\ncookie, and `server.webSocketAllowedOrigins` keeps pages on other sites out.\n\n")
	case "token":
		b.WriteString("Callers send `Authorization: Bearer <JWT>`, signed with `JWT_SECRET` (HS256)\nwith issuer `" + opts.namespace + "`; `MemberClaims` turns the claims into the member.\nBrowsers cannot set that header on a WebSocket, so this suits other services\nand native clients.\n\n")
	default:
		b.WriteString("Anyone who can reach the server can join; choose `--auth session` or\n`--auth token` to restrict it.\n\n")
	}
	if opts.services.on("redis") {
		b.WriteString("With Redis, the `broadcast` section carries each broadcast to every instance,\nso the app can run behind a load balancer.\n\n")
	} else {
		b.WriteString("Broadcasts reach this process only; add a `broadcast` backplane (for example\nRedis) before running several instances.\n\n")
	}
	return b.String()
}
