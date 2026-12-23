package main

import (
	"fmt"
	"strings"
)

func databaseSection(opts newOptions) string {
	names := opts.services.connections()
	if len(names) == 0 {
		return "database: {}\n"
	}
	var b strings.Builder
	b.WriteString("database:\n  connections:\n")
	for _, name := range names {
		fmt.Fprintf(&b, "    %s: {}%s# DATABASE_%s_URL\n", name, pad(name, 26), strings.ToUpper(name))
	}
	return b.String()
}

func pad(s string, width int) string {
	if len(s) >= width {
		return " "
	}
	return strings.Repeat(" ", width-len(s))
}

func sessionDriver(opts newOptions) string {
	if opts.services.on("redis") {
		return "redis"
	}
	return "database"
}

func llmEnvKey(provider string) string {
	return map[string]string{"anthropic": "ANTHROPIC_API_KEY", "openai": "OPENAI_API_KEY"}[provider]
}

func serviceSections(opts newOptions) string {
	s := opts.services
	var b strings.Builder
	var params []string
	if opts.typ == "mcp" {
		section, mcpParams := mcpSections(opts)
		b.WriteString(section)
		params = append(params, mcpParams...)
	} else if usesAPIKey(opts) {
		section, param := apiKeySection()
		b.WriteString(section)
		params = append(params, param)
	} else if tokenAuth(opts) {
		b.WriteString("\n## Callers send a JWT signed with JWT_SECRET; MemberClaims turns its claims into the member.\n")
		fmt.Fprintf(&b, "auth:\n  user: Member\n  jwt:\n    key: \"%%jwt.secret%%\"\n    alg: HS256\n    issuer: %s\n    resolver: MemberClaims\n", opts.namespace)
		params = append(params, "  jwt.secret: \"%env(JWT_SECRET)%\"\n")
	}
	if len(s) > 0 {
		b.WriteString("\n## Services chosen with gebweb new; config/services_test.yaml switches them\n## to in-memory stores for the tests.\n")
	}
	if s.on("redis") {
		b.WriteString("redis: {}                            # REDIS_URL names the server\n")
		b.WriteString("cache:\n  driver: redis\n  ttl: 300\n")
		b.WriteString("idempotency:\n  driver: redis\n")
		b.WriteString("locks:\n  driver: redis\n")
		if opts.typ == "realtime" {
			b.WriteString("broadcast:\n  backplane: redis              # every instance's hub sees each broadcast\n")
		}
	}
	if s.on("jobs") {
		b.WriteString("jobs:\n  maxAttempts: 5\n")
	}
	if s.on("scheduler") {
		b.WriteString("scheduler: {}\n")
	}
	if s.on("broker") {
		b.WriteString(messagingSection(opts))
	}
	if s.on("logging") {
		b.WriteString(loggerSection(opts))
	}
	if s.on("mailer") {
		b.WriteString("mailer:\n  url: \"%env(MAILER_URL)%\"\n  from: \"noreply@example.com\"\n")
		if !opts.pages() {
			b.WriteString("views:\n  dir: templates                     # mail templates\n")
		}
	}
	if s.on("storage") {
		b.WriteString("storage:\n  url: \"%env(STORAGE_URL)%\"\n")
	}
	if s.on("llm") {
		provider := s["llm"]
		fmt.Fprintf(&b, "llm:\n  provider: %s\n", provider)
		if provider == "bedrock" {
			b.WriteString("  region: \"%env(AWS_REGION)%\"\n")
		} else {
			fmt.Fprintf(&b, "  apiKey: \"%%env(%s)%%\"\n", llmEnvKey(provider))
		}
		b.WriteString("  timeoutMs: 30000\n")
		params = append(params, "  llm.model: \"%env(LLM_MODEL)%\"\n")
	}
	if s.on("metrics") {
		b.WriteString("## Outside dev and test, /metrics answers only these addresses; add your\n## Prometheus host or a token.\n")
		b.WriteString("metrics:\n  path: /metrics\n" + proxyAllowIpsNote("  ") + "  allowIps: [\"127.0.0.1\"]\n")
	}
	if s.on("i18n") {
		b.WriteString("i18n:\n  locales: [en, fr]\n  default: en\n  messages: messages\n")
	}
	if s.on("auth") {
		if opts.pages() {
			b.WriteString("auth:\n  user: User\n  loginPath: /auth/login\n")
			fmt.Fprintf(&b, "auth_flows:\n  provider: UserAccounts\n  issuer: %s\n", opts.namespace)
		} else {
			params = append(params, "  jwt.secret: \"%env(JWT_SECRET)%\"\n")
			fmt.Fprintf(&b, "auth:\n  user: User\n  jwt:\n    key: \"%%jwt.secret%%\"\n    alg: HS256\n    issuer: %s\n    resolver: UserClaims\n", opts.namespace)
		}
	}
	if opts.typ == "agent" {
		section, agentParams := agentSections()
		b.WriteString(section)
		params = append(params, agentParams...)
	}
	if len(params) > 0 {
		b.WriteString("parameters:\n")
		for _, p := range params {
			b.WriteString(p)
		}
	}
	return b.String()
}

func messagingSection(opts newOptions) string {
	var b strings.Builder
	b.WriteString("messaging:\n  events:\n")
	switch opts.services["broker"] {
	case "rabbitmq":
		b.WriteString("    url: \"%env(MESSAGING_EVENTS_URL)%\"\n    queue: events\n")
	case "kafka":
		fmt.Fprintf(&b, "    url: \"%%env(MESSAGING_EVENTS_URL)%%\"\n    topic: events\n    groupId: %s\n", opts.namespace)
	case "stomp":
		b.WriteString("    url: \"%env(MESSAGING_EVENTS_URL)%\"\n    destination: /queue/events\n")
	case "sqs":
		b.WriteString("    driver: sqs\n    queueUrl: \"%env(SQS_QUEUE_URL)%\"\n    region: \"%env(AWS_REGION)%\"\n")
	}
	return b.String()
}

func loggerSection(opts newOptions) string {
	format, sink := opts.services.logging()
	var b strings.Builder
	fmt.Fprintf(&b, "logger:\n  level: info\n  format: %s\n  sinks:\n    - driver: %s\n", format, sink)
	switch sink {
	case "file":
		b.WriteString("      path: var/log/app.log\n")
	case "syslog":
		b.WriteString("      address: \"%env(SYSLOG_ADDRESS:-localhost:514)%\"\n")
	case "cloudwatch":
		b.WriteString("      region: \"%env(AWS_REGION)%\"\n      group: \"%env(LOG_GROUP)%\"\n")
	case "s3":
		b.WriteString("      bucket: \"%env(LOG_BUCKET)%\"\n      region: \"%env(AWS_REGION)%\"\n")
	}
	return b.String()
}

func commentedExamples(opts newOptions) string {
	s := opts.services
	var b strings.Builder
	if !s.on("jobs") {
		b.WriteString("# jobs:\n#   maxAttempts: 5\n")
	}
	if !s.on("mailer") {
		b.WriteString("# mailer:\n")
		b.WriteString("#   url: \"log:\"                     # MAILER_URL overrides\n")
		b.WriteString("#   from: \"noreply@example.com\"\n")
	}
	if !s.on("redis") {
		b.WriteString("# redis:\n")
		b.WriteString("#   url: \"redis://localhost:6379/0\"  # REDIS_URL overrides\n")
		b.WriteString("# cache:\n#   driver: redis\n#   ttl: 300\n")
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n## More features: uncomment a section to turn it on.\n" + b.String()
}

func servicesTestContent(opts newOptions) string {
	s := opts.services
	var b strings.Builder
	if s.on("redis") {
		b.WriteString("redis:\n  enabled: false\n")
		b.WriteString("cache:\n  driver: memory\n")
		if opts.pages() {
			b.WriteString("session:\n  driver: memory\n")
		}
		if opts.security.rateLimit {
			b.WriteString("rateLimit:\n  driver: memory\n")
		}
		if opts.security.abuseGuard || opts.security.waf {
			b.WriteString("bans:\n  driver: memory\n")
		}
		b.WriteString("idempotency:\n  driver: memory\nlocks:\n  driver: memory\n")
		if opts.typ == "realtime" {
			b.WriteString("broadcast:\n  backplane: local\n")
		}
	}
	if s.on("broker") {
		b.WriteString("messaging:\n  enabled: false\n")
	}
	if s.on("logging") {
		b.WriteString("logger:\n  enabled: false\n")
	}
	if opts.typ == "agent" {
		b.WriteString("parameters:\n  chat.perSecond: 0                  # no refill, so limit tests are exact\n")
	}
	if waf := wafLogOverlay(opts.security); waf != "" {
		b.WriteString("## The WAF logs matches instead of blocking them.\n" + waf)
	}
	if b.Len() == 0 {
		return ""
	}
	return "## Merged over services.yaml when GEBWEB_ENV=test: in-memory stores, no broker\n## and the default logger, so the tests need no running services. .env.test\n## points the mailer, storage and named connections at memory or SQLite.\n" + b.String()
}

// servicesProdContent reads credentials from the encrypted store when GEBWEB_ENV is prod or unset.
func servicesProdContent(opts newOptions) string {
	s := opts.services
	var b strings.Builder
	b.WriteString("## Merged over services.yaml when GEBWEB_ENV is prod or unset. %secret(NAME)%\n")
	b.WriteString("## reads the environment variable NAME first, then config/secrets/prod/NAME.enc\n")
	b.WriteString("## (gebweb secrets set NAME --env prod).\n")
	if opts.pages() {
		b.WriteString("csrf:\n  secret: \"%secret(CSRF_SECRET)%\"\n")
	}
	if s.on("mailer") {
		b.WriteString("mailer:\n  url: \"%secret(MAILER_URL)%\"\n")
	}
	if s.on("llm") && s["llm"] != "bedrock" {
		fmt.Fprintf(&b, "llm:\n  apiKey: \"%%secret(%s)%%\"\n", llmEnvKey(s["llm"]))
	}
	if signsWithJWTSecret(opts) {
		b.WriteString("parameters:\n  jwt.secret: \"%secret(JWT_SECRET)%\"\n")
	}
	if opts.typ == "mcp" && opts.auth == "apikey" {
		b.WriteString("parameters:\n  mcp.apiKey: \"%secret(MCP_API_KEY)%\"\n")
	}
	if usesAPIKey(opts) {
		b.WriteString("parameters:\n  api.key: \"%secret(API_KEY)%\"\n")
	}
	if opts.typ == "worker" && opts.auth == "token" {
		b.WriteString("parameters:\n  ops.token: \"%secret(OPS_TOKEN)%\"\n")
	}
	return b.String()
}

type envVar struct {
	name, dev, example, test, note string
}

func serviceEnvVars(opts newOptions, secret func() string) []envVar {
	s := opts.services
	var vars []envVar
	for _, name := range s.connections() {
		key := "DATABASE_" + strings.ToUpper(name) + "_URL"
		vars = append(vars, envVar{key, databaseURL(opts.db, name), databaseURL(opts.db, name), databaseURL(opts.db, name+"_test"), ""})
	}
	if s.on("redis") {
		url := "redis://localhost:6379/0"
		vars = append(vars, envVar{"REDIS_URL", url, url, "", ""})
	}
	aws := false
	switch s["broker"] {
	case "rabbitmq":
		vars = append(vars, envVar{"MESSAGING_EVENTS_URL", "amqp://app:app@localhost:5672/", "amqp://user:password@localhost:5672/", "", ""})
	case "kafka":
		vars = append(vars, envVar{"MESSAGING_EVENTS_URL", "kafka://localhost:9092", "kafka://localhost:9092", "", ""})
	case "stomp":
		vars = append(vars, envVar{"MESSAGING_EVENTS_URL", "stomp://admin:admin@localhost:61613", "stomp://user:password@localhost:61613", "", ""})
	case "sqs":
		queue := "http://localhost:4566/000000000000/events"
		vars = append(vars, envVar{"SQS_QUEUE_URL", queue, queue, queue, ""})
		aws = true
	}
	if s.on("logging") {
		switch _, sink := s.logging(); sink {
		case "syslog":
			vars = append(vars, envVar{"SYSLOG_ADDRESS", "localhost:514", "localhost:514", "", ""})
		case "cloudwatch":
			vars = append(vars, envVar{"LOG_GROUP", opts.namespace, opts.namespace, "", ""})
			aws = true
		case "s3":
			vars = append(vars, envVar{"LOG_BUCKET", "logs", "logs", "", ""})
			aws = true
		}
	}
	switch s["mailer"] {
	case "log":
		vars = append(vars, envVar{"MAILER_URL", "log:", "smtp://user:password@smtp.example.com:587", "memory:", ""})
	case "smtp":
		vars = append(vars, envVar{"MAILER_URL", "smtp://localhost:1025", "smtp://user:password@smtp.example.com:587", "memory:", ""})
	case "ses":
		vars = append(vars, envVar{"MAILER_URL", "ses://us-east-1", "ses://us-east-1", "memory:", ""})
		aws = true
	}
	switch s["storage"] {
	case "file":
		vars = append(vars, envVar{"STORAGE_URL", "file:var/storage", "file:var/storage", "memory:", ""})
	case "s3":
		url := "s3://uploads?region=us-east-1&endpoint=http://localhost:9000"
		vars = append(vars, envVar{"STORAGE_URL", url, "s3://BUCKET?region=REGION", "memory:", ""})
		aws = true
	}
	if s.on("llm") {
		if key := llmEnvKey(s["llm"]); key != "" {
			vars = append(vars, envVar{key, "", "", "test-only-key", "the provider's API key"})
		} else {
			aws = true
		}
		vars = append(vars, envVar{"LLM_MODEL", "", "", "test-model", "a model your account can use"})
	}
	if aws {
		vars = append(vars,
			envVar{"AWS_REGION", "us-east-1", "us-east-1", "us-east-1", ""},
			envVar{"AWS_ACCESS_KEY_ID", "devaccess", "", "test-only", "AWS credentials; any value works for the local services in compose.yaml"},
			envVar{"AWS_SECRET_ACCESS_KEY", "devsecret123", "", "test-only", ""},
		)
	}
	if opts.typ == "worker" && opts.auth == "token" {
		vars = append(vars, envVar{"OPS_TOKEN", secret(), "", "test-only-ops-token-do-not-use-in-production", "the bearer token for /metrics; generate one with: openssl rand -hex 32"})
	}
	if opts.typ == "mcp" {
		vars = append(vars, mcpEnvVars(opts, secret)...)
	}
	if opts.typ == "agent" {
		vars = append(vars, agentEnvVars()...)
	}
	if usesAPIKey(opts) {
		vars = append(vars, envVar{"API_KEY", secret(), "", "test-only-api-key-do-not-use-in-production", "the key callers send in X-API-Key; generate one with: openssl rand -hex 32"})
	}
	if signsWithJWTSecret(opts) {
		vars = append(vars, envVar{"JWT_SECRET", secret(), "", "test-only-jwt-secret-do-not-use-in-production", "generate one with: openssl rand -hex 32"})
	}
	return vars
}

func writeEnvVars(b *strings.Builder, vars []envVar, value func(envVar) string, notes bool) {
	for _, v := range vars {
		val := value(v)
		if val == "" && !notes {
			continue
		}
		if notes && v.note != "" {
			fmt.Fprintf(b, "# %s\n", strings.ToUpper(v.note[:1])+v.note[1:])
		}
		fmt.Fprintf(b, "%s=%s\n", v.name, val)
	}
}

func servicesReadme(opts newOptions) string {
	s := opts.services
	if len(s) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## Services\n\nEach service below has a sample module and a test. Its variables are in\n.env.example. The tests switch every service to an in-memory stand-in\n(config/services_test.yaml and .env.test), so they need no running services.\n")
	if s["broker"] != "" || s["llm"] != "" {
		b.WriteString("Broker publishing and LLM calls are stubbed only inside the tests: a server\nstarted with GEBWEB_ENV=test has the broker off and no LLM key.\n")
	}
	if opts.docker {
		b.WriteString("compose.yaml starts the backing services for development; the app reaches\nthem on their published ports.\n")
	}
	b.WriteString("\n")
	item := func(text string) { b.WriteString("- " + text + "\n") }
	if names := s.connections(); len(names) > 0 {
		item("Databases: `" + strings.Join(names, "`, `") + "` beside the default, each from `DATABASE_<NAME>_URL`; GET /status/connections pings them.")
	}
	worker := opts.typ == "worker"
	if s.on("redis") && worker {
		item("Redis (`REDIS_URL`) holds the cache, idempotency keys and locks.")
	} else if s.on("redis") {
		item("Redis (`REDIS_URL`) holds the cache, sessions, rate limits, bans, idempotency keys and locks; GET /token is a cached response.")
	}
	if s.on("jobs") && worker {
		item("Jobs: `widget.process` loads a widget by id; a missing widget fails the attempt and retries.")
	} else if s.on("jobs") {
		item("Jobs: POST /welcome queues a job that the worker runs.")
	}
	if s.on("scheduler") {
		item("Scheduler: a widget report task runs on a cron schedule in the jobs worker.")
	}
	if broker := s["broker"]; broker != "" && worker {
		item("Broker (" + broker + "): an `@OnMessage` handler consumes the `events` handle.")
	} else if broker != "" {
		item("Broker (" + broker + "): the `events` handle; POST /events publishes and an `@OnMessage` handler consumes.")
	}
	if s.on("logging") {
		format, sink := s.logging()
		item("Logging: " + format + " lines to " + sink + ", in the logger section.")
	}
	if m := s["mailer"]; m != "" {
		item("Mailer (" + m + ", `MAILER_URL`): POST /contact sends a confirmation from templates/emails/.")
	}
	if st := s["storage"]; st != "" {
		item("Storage (" + st + ", `STORAGE_URL`): POST /uploads stores a file.")
	}
	if l := s["llm"]; l != "" {
		item("LLM (" + l + "): POST /summary summarises text with `LLM_MODEL`.")
	}
	if s.on("secrets") {
		item("Secrets: config/services_prod.yaml reads production values with `%secret()%`; run `gebweb secrets init` and see the secrets chapter of the manual.")
	}
	if s.on("metrics") {
		item("Metrics: Prometheus text at GET /metrics.")
	}
	if s.on("i18n") {
		item("Translations: messages/en.yaml and messages/fr.yaml; GET /greeting follows Accept-Language.")
	}
	if s.on("auth") {
		if opts.pages() {
			item("Accounts: sign-up at /signup, sign-in at /auth/login and a signed-in page at /account.")
		} else {
			item("Accounts: POST /auth/register, POST /auth/token (a JWT signed with `JWT_SECRET`) and GET /me.")
		}
	}
	if s.on("jobs") && !worker {
		b.WriteString("\nThe worker (src/worker.gb) runs queued jobs and scheduled tasks:\n\n    gebweb worker --entry " + opts.namespace + ".worker\n")
	}
	if s.on("broker") && !worker {
		b.WriteString("\nThe message handlers run in their own worker process:\n\n    gebweb worker --entry " + opts.namespace + ".worker --messaging-only\n")
	}
	b.WriteString("\n")
	return b.String()
}

// proxyAllowIpsNote warns that a same-host proxy makes every client 127.0.0.1 unless it is trusted.
func proxyAllowIpsNote(indent string) string {
	return indent + "## With a reverse proxy on this host, set server.trustedProxies, or\n" +
		indent + "## 127.0.0.1 admits every client the proxy forwards.\n"
}
