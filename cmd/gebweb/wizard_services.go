package main

import (
	"bufio"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// services maps each chosen service group to its variant ("" for a group without variants).
type services map[string]string

func (s services) on(name string) bool {
	_, ok := s[name]
	return ok
}

type serviceGroup struct {
	name     string
	label    string
	variants []string
}

var serviceGroups = []serviceGroup{
	{"connections", "Extra database connections?", nil},
	{"redis", "Redis for the cache, sessions, rate limits and locks?", nil},
	{"jobs", "Background jobs with a worker?", nil},
	{"scheduler", "Scheduled tasks (runs in the jobs worker)?", nil},
	{"broker", "A message broker?", []string{"rabbitmq", "kafka", "sqs", "stomp"}},
	{"logging", "Configure logging?", nil},
	{"mailer", "A mailer?", []string{"log", "smtp", "ses"}},
	{"storage", "File storage?", []string{"file", "s3"}},
	{"llm", "An LLM client?", []string{"anthropic", "openai", "bedrock"}},
	{"secrets", "Encrypted secrets in production?", nil},
	{"metrics", "Prometheus metrics?", nil},
	{"i18n", "Translations (en, fr)?", nil},
	{"auth", "User accounts?", nil},
}

var (
	logFormats     = []string{"text", "json"}
	logSinks       = []string{"stdout", "file", "syslog", "cloudwatch", "s3", "database"}
	connectionName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

func findGroup(name string) (serviceGroup, bool) {
	for _, g := range serviceGroups {
		if g.name == name {
			return g, true
		}
	}
	return serviceGroup{}, false
}

func defaultVariant(g serviceGroup) string {
	switch g.name {
	case "connections":
		return "reporting"
	case "logging":
		return "text:stdout"
	}
	if len(g.variants) > 0 {
		return g.variants[0]
	}
	return ""
}

func parseWith(spec string, into services) error {
	for _, item := range strings.Split(spec, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		name, variant, hasVariant := strings.Cut(item, "=")
		if name == "all" && !hasVariant {
			for _, g := range serviceGroups {
				if !into.on(g.name) {
					into[g.name] = defaultVariant(g)
				}
			}
			continue
		}
		g, ok := findGroup(name)
		if !ok {
			var known []string
			for _, g := range serviceGroups {
				known = append(known, g.name)
			}
			return fmt.Errorf("unknown service %q (known: %s, all)", name, strings.Join(known, ", "))
		}
		if !hasVariant {
			into[name] = defaultVariant(g)
			continue
		}
		v, err := checkVariant(g, variant)
		if err != nil {
			return err
		}
		into[name] = v
	}
	return nil
}

func checkVariant(g serviceGroup, variant string) (string, error) {
	switch g.name {
	case "connections":
		return checkConnectionNames(variant)
	case "logging":
		return checkLogging(variant)
	}
	if g.variants == nil {
		return "", fmt.Errorf("service %s takes no variant", g.name)
	}
	if !slices.Contains(g.variants, variant) {
		return "", fmt.Errorf("unknown %s variant %q (want %s)", g.name, variant, strings.Join(g.variants, ", "))
	}
	return variant, nil
}

func checkConnectionNames(spec string) (string, error) {
	var names []string
	for _, name := range strings.Split(spec, "+") {
		name = strings.TrimSpace(name)
		if !connectionName.MatchString(name) || name == "default" {
			return "", fmt.Errorf("connection name %q must be lower-case letters, digits and _ and not default", name)
		}
		if slices.Contains(names, name) {
			return "", fmt.Errorf("connection %q is listed twice", name)
		}
		names = append(names, name)
	}
	return strings.Join(names, "+"), nil
}

// checkLogging reads format:sink, a bare format (to stdout) or a bare sink (as text).
func checkLogging(spec string) (string, error) {
	format, sink, both := strings.Cut(spec, ":")
	if !both {
		if slices.Contains(logFormats, spec) {
			format, sink = spec, "stdout"
		} else {
			format, sink = "text", spec
		}
	}
	if !slices.Contains(logFormats, format) {
		return "", fmt.Errorf("unknown log format %q (want %s)", format, strings.Join(logFormats, ", "))
	}
	if !slices.Contains(logSinks, sink) {
		return "", fmt.Errorf("unknown log sink %q (want %s)", sink, strings.Join(logSinks, ", "))
	}
	return format + ":" + sink, nil
}

func (s services) connections() []string {
	if !s.on("connections") {
		return nil
	}
	return strings.Split(s["connections"], "+")
}

func (s services) logging() (string, string) {
	format, sink, _ := strings.Cut(s["logging"], ":")
	return format, sink
}

func (s services) worker() bool {
	return s.on("jobs") || s.on("broker")
}

func completeServices(opts *newOptions) {
	if opts.typ == "worker" {
		completeWorker(opts)
	}
	completeAgent(opts)
	if opts.services.on("auth") && opts.pages() && !opts.services.on("mailer") {
		opts.services["mailer"] = "log"
	}
	if opts.services.on("scheduler") {
		opts.services["jobs"] = ""
	}
}

// promptServices asks about each group the type accepts; accounts come from the auth question instead.
func promptServices(r *bufio.Reader, t projectType) services {
	chosen := services{}
	if !promptYesNo(r, "Configure more services (databases, Redis, jobs, broker, mail, storage, LLM, ...)?", false) {
		return chosen
	}
	for _, g := range serviceGroups {
		if g.name == "auth" || !t.accepts(g.name) {
			continue
		}
		if !promptYesNo(r, g.label, false) {
			continue
		}
		switch {
		case g.name == "connections":
			for {
				names, err := checkConnectionNames(promptLine(r, "Connection names, joined by +", defaultVariant(g)))
				if err == nil {
					chosen[g.name] = names
					break
				}
				if atEOF(r) {
					chosen[g.name] = defaultVariant(g)
					break
				}
				fmt.Println(err)
			}
		case g.name == "logging":
			format := promptChoice(r, "Log format", logFormats, "text")
			sink := promptChoice(r, "Log destination", logSinks, "stdout")
			if v, err := checkLogging(format + ":" + sink); err == nil {
				chosen[g.name] = v
			} else {
				fmt.Println(err)
				chosen[g.name] = defaultVariant(g)
			}
		case g.variants != nil:
			v := promptChoice(r, strings.TrimSuffix(g.label, "?"), g.variants, g.variants[0])
			if !slices.Contains(g.variants, v) {
				fmt.Printf("unknown choice %q; using %s\n", v, g.variants[0])
				v = g.variants[0]
			}
			chosen[g.name] = v
		default:
			chosen[g.name] = ""
		}
	}
	return chosen
}
