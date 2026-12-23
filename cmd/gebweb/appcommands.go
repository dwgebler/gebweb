package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"

	"gopkg.in/yaml.v3"
)

// runEntryReport runs the app entry with reportVar naming a temp file the app writes JSON to instead of serving.
func runEntryReport(label, entry, reportVar string, env []string) ([]byte, int) {
	if !fileExists(entry) {
		fmt.Fprintf(os.Stderr, "%s: entry %s not found (pass --entry)\n", label, entry)
		return nil, 1
	}
	report, err := os.CreateTemp("", "gebweb-report-*.json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", label, err)
		return nil, 1
	}
	reportPath := report.Name()
	report.Close()
	os.Remove(reportPath)
	defer os.Remove(reportPath)
	cmd := exec.Command("geblang", entry)
	cmd.Env = append(append(os.Environ(), env...), reportVar+"="+reportPath)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", label, err)
		return nil, 1
	}
	raw, err := os.ReadFile(reportPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %s did not call gebweb.cli or gebweb.serve\n", label, entry)
		return nil, 1
	}
	return raw, 0
}

// takeFlag removes `--name value` or `--name=value` from args.
func takeFlag(args []string, name string) (string, bool, []string, error) {
	var rest []string
	value, found := "", false
	for i := 0; i < len(args); i++ {
		if v, ok := strings.CutPrefix(args[i], name+"="); ok {
			value, found = v, true
			continue
		}
		if args[i] == name {
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "--") {
				return "", false, nil, fmt.Errorf("%s needs a value", name)
			}
			value, found = args[i+1], true
			i++
			continue
		}
		rest = append(rest, args[i])
	}
	return value, found, rest, nil
}

func takeSwitch(args []string, name string) (bool, []string) {
	var rest []string
	found := false
	for _, a := range args {
		if a == name {
			found = true
			continue
		}
		rest = append(rest, a)
	}
	return found, rest
}

func printBansHelp(w io.Writer) {
	fmt.Fprintln(w, "usage: gebweb bans list [--json] [--entry <file>]")
	fmt.Fprintln(w, "       gebweb bans ban <key> --seconds N [--reason TEXT] [--entry <file>]")
	fmt.Fprintln(w, "       gebweb bans unban <key> [--entry <file>]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "List, add and lift the bans the WAF and abuse guard share, in the store")
	fmt.Fprintln(w, "of the app's bans section. The store must be shared (driver: redis): a")
	fmt.Fprintln(w, "memory store lives inside the server process. An IPv6 key bans its /64.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "The command runs the entry file with GEBWEB_BANS set; gebweb.cli and")
	fmt.Fprintln(w, "gebweb.serve then run the action instead of serving.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Options:")
	fmt.Fprintln(w, "  --entry <file>   The app entry. Default: src/main.gb.")
	fmt.Fprintln(w, "  --json           list: print the bans as JSON.")
	fmt.Fprintln(w, "  --seconds N      ban: the ban length in seconds (required).")
	fmt.Fprintln(w, "  --reason TEXT    ban: a note kept with the ban.")
}

func runBans(args []string) int {
	if len(args) == 0 || hasHelpFlag(args) {
		printBansHelp(os.Stdout)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	action := args[0]
	if action != "list" && action != "ban" && action != "unban" {
		fmt.Fprintf(os.Stderr, "gebweb bans: unknown subcommand %q (list, ban, unban)\n", action)
		return 2
	}
	label := "gebweb bans " + action
	entry, _, rest, err := takeFlag(args[1:], "--entry")
	if err == nil && entry == "" {
		entry = "src/main.gb"
	}
	var seconds, reason string
	var hasSeconds bool
	if err == nil {
		seconds, hasSeconds, rest, err = takeFlag(rest, "--seconds")
	}
	if err == nil {
		reason, _, rest, err = takeFlag(rest, "--reason")
	}
	asJSON, rest := takeSwitch(rest, "--json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", label, err)
		return 2
	}
	for _, a := range rest {
		if strings.HasPrefix(a, "-") {
			fmt.Fprintf(os.Stderr, "%s: unknown flag %q\n", label, a)
			return 2
		}
	}
	key := ""
	switch {
	case action == "list" && len(rest) != 0:
		fmt.Fprintf(os.Stderr, "%s: unexpected argument %q\n", label, rest[0])
		return 2
	case action != "list" && len(rest) != 1:
		fmt.Fprintf(os.Stderr, "%s: needs exactly one key\n", label)
		return 2
	case action != "list":
		key = rest[0]
	}
	if action == "ban" {
		if n, convErr := strconv.Atoi(seconds); !hasSeconds || convErr != nil || n <= 0 {
			fmt.Fprintf(os.Stderr, "%s: --seconds must be a positive number of seconds\n", label)
			return 2
		}
	} else if hasSeconds || reason != "" {
		fmt.Fprintf(os.Stderr, "%s: --seconds and --reason apply to ban only\n", label)
		return 2
	}
	if seconds == "" {
		seconds = "0"
	}
	raw, code := runEntryReport(label, entry, "GEBWEB_BANS", []string{
		"GEBWEB_BANS_ACTION=" + action, "GEBWEB_BANS_KEY=" + key,
		"GEBWEB_BANS_SECONDS=" + seconds, "GEBWEB_BANS_REASON=" + reason,
	})
	if code != 0 {
		return code
	}
	var result struct {
		Error    string           `json:"error"`
		Bans     []map[string]any `json:"bans"`
		Ban      map[string]any   `json:"ban"`
		Unbanned *bool            `json:"unbanned"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		fmt.Fprintf(os.Stderr, "%s: reading the report: %v\n", label, err)
		return 1
	}
	if result.Error != "" {
		fmt.Fprintf(os.Stderr, "%s: %s\n", label, result.Error)
		return 1
	}
	switch action {
	case "list":
		if asJSON {
			out, _ := json.MarshalIndent(result.Bans, "", "  ")
			fmt.Println(string(out))
			return 0
		}
		printBanTable(os.Stdout, result.Bans)
	case "ban":
		fmt.Printf("banned %v for %vs\n", result.Ban["key"], result.Ban["expiresIn"])
	case "unban":
		if result.Unbanned == nil || !*result.Unbanned {
			fmt.Fprintf(os.Stderr, "%s: %s is not banned\n", label, key)
			return 1
		}
		fmt.Printf("unbanned %s\n", key)
	}
	return 0
}

func printBanTable(w io.Writer, bans []map[string]any) {
	if len(bans) == 0 {
		fmt.Fprintln(w, "no active bans")
		return
	}
	sort.Slice(bans, func(i, j int) bool { return fmt.Sprint(bans[i]["key"]) < fmt.Sprint(bans[j]["key"]) })
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "KEY\tGUARD\tRULE\tHITS\tSECONDS LEFT\tREASON")
	for _, b := range bans {
		fmt.Fprintf(tw, "%v\t%v\t%v\t%v\t%v\t%v\n", b["key"], b["guard"], b["rule"], b["hits"], b["expiresIn"], b["reason"])
	}
	tw.Flush()
}

func printOpenAPIHelp(w io.Writer) {
	fmt.Fprintln(w, "usage: gebweb openapi [--out <file>] [--format json|yaml] [--entry <file>]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Write the app's OpenAPI document, the one /openapi.json serves, even when")
	fmt.Fprintln(w, "the docs routes are turned off. It goes to stdout unless --out is given;")
	fmt.Fprintln(w, "an --out path ending .yaml or .yml selects YAML.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "The command runs the entry file with GEBWEB_OPENAPI set. The app does not")
	fmt.Fprintln(w, "start, so no connection opens unless an auth hook class takes one: the")
	fmt.Fprintln(w, "auth section is built as the server builds it. Point DATABASE_URL at a")
	fmt.Fprintln(w, "SQLite file to export where the real database is out of reach.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Options:")
	fmt.Fprintln(w, "  --entry <file>   The app entry. Default: src/main.gb.")
	fmt.Fprintln(w, "  --out <file>     Write to a file instead of stdout.")
	fmt.Fprintln(w, "  --format FORMAT  json (default) or yaml.")
}

func runOpenAPI(args []string) int {
	if hasHelpFlag(args) {
		printOpenAPIHelp(os.Stdout)
		return 0
	}
	const label = "gebweb openapi"
	entry, _, rest, err := takeFlag(args, "--entry")
	var out, format string
	if err == nil {
		out, _, rest, err = takeFlag(rest, "--out")
	}
	if err == nil {
		format, _, rest, err = takeFlag(rest, "--format")
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", label, err)
		return 2
	}
	if len(rest) != 0 {
		fmt.Fprintf(os.Stderr, "%s: unexpected argument %q\n", label, rest[0])
		return 2
	}
	if entry == "" {
		entry = "src/main.gb"
	}
	if format == "" {
		format = "json"
		if strings.HasSuffix(out, ".yaml") || strings.HasSuffix(out, ".yml") {
			format = "yaml"
		}
	}
	if format != "json" && format != "yaml" {
		fmt.Fprintf(os.Stderr, "%s: --format must be json or yaml\n", label)
		return 2
	}
	raw, code := runEntryReport(label, entry, "GEBWEB_OPENAPI", nil)
	if code != 0 {
		return code
	}
	var doc []byte
	if format == "yaml" {
		var node yaml.Node
		if err := yaml.Unmarshal(raw, &node); err != nil {
			fmt.Fprintf(os.Stderr, "%s: reading the document: %v\n", label, err)
			return 1
		}
		doc, err = encodeYAML(&node)
	} else {
		var buf bytes.Buffer
		err = json.Indent(&buf, raw, "", "  ")
		buf.WriteString("\n")
		doc = buf.Bytes()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", label, err)
		return 1
	}
	if out == "" {
		os.Stdout.Write(doc)
		return 0
	}
	if err := os.WriteFile(out, doc, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", label, err)
		return 1
	}
	fmt.Printf("wrote %s\n", out)
	return 0
}

// encodeYAML writes flow-free block YAML with two-space indentation; JSON input decodes to flow style otherwise.
func encodeYAML(node *yaml.Node) ([]byte, error) {
	clearFlowStyle(node)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(node); err != nil {
		return nil, err
	}
	enc.Close()
	return buf.Bytes(), nil
}

func clearFlowStyle(n *yaml.Node) {
	n.Style &^= yaml.FlowStyle
	if n.Kind == yaml.ScalarNode && n.Tag == "!!str" {
		n.Style &^= yaml.DoubleQuotedStyle
	}
	for _, c := range n.Content {
		clearFlowStyle(c)
	}
}

func printConfigHelp(w io.Writer) {
	fmt.Fprintln(w, "usage: gebweb config [--env NAME] [--section NAME] [--json] [--entry <file>]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Print the configuration the app loads: config/services.yaml with its")
	fmt.Fprintln(w, "imports and the overlay for the environment, markers resolved. A value")
	io.WriteString(w, "that came from a %env(...)%, %secret(...)% or %parameter% marker carries\n")
	fmt.Fprintln(w, "the marker as a comment, and each section names the file it came from.")
	io.WriteString(w, "Passwords in URLs, values of secret-looking keys and %secret()% values\n")
	fmt.Fprintln(w, "print as xxxxx.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Options:")
	fmt.Fprintln(w, "  --entry <file>   The app entry. Default: src/main.gb.")
	fmt.Fprintln(w, "  --env NAME       Load as GEBWEB_ENV=NAME, selecting services_NAME.yaml.")
	fmt.Fprintln(w, "                   Default: GEBWEB_ENV, else prod.")
	fmt.Fprintln(w, "  --section NAME   Print one top-level section.")
	fmt.Fprintln(w, "  --json           Print the values as JSON, without comments.")
}

func runConfig(args []string) int {
	if hasHelpFlag(args) {
		printConfigHelp(os.Stdout)
		return 0
	}
	const label = "gebweb config"
	entry, _, rest, err := takeFlag(args, "--entry")
	var env, section string
	if err == nil {
		env, _, rest, err = takeFlag(rest, "--env")
	}
	if err == nil {
		section, _, rest, err = takeFlag(rest, "--section")
	}
	asJSON, rest := takeSwitch(rest, "--json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", label, err)
		return 2
	}
	if len(rest) != 0 {
		fmt.Fprintf(os.Stderr, "%s: unexpected argument %q\n", label, rest[0])
		return 2
	}
	if entry == "" {
		entry = "src/main.gb"
	}
	var extra []string
	if env != "" {
		extra = append(extra, "GEBWEB_ENV="+env)
	}
	raw, code := runEntryReport(label, entry, "GEBWEB_CONFIG_DUMP", extra)
	if code != 0 {
		return code
	}
	var report yaml.Node
	if err := yaml.Unmarshal(raw, &report); err != nil {
		fmt.Fprintf(os.Stderr, "%s: reading the report: %v\n", label, err)
		return 1
	}
	sections := mappingValue(report.Content[0], "sections")
	markers := map[string]string{}
	sources := map[string]string{}
	if m := mappingValue(report.Content[0], "markers"); m != nil {
		_ = m.Decode(&markers)
	}
	if s := mappingValue(report.Content[0], "sources"); s != nil {
		_ = s.Decode(&sources)
	}
	if sections == nil {
		sections = &yaml.Node{Kind: yaml.MappingNode}
	}
	if section != "" {
		only := mappingValue(sections, section)
		if only == nil {
			fmt.Fprintf(os.Stderr, "%s: the configuration has no %s section\n", label, section)
			return 1
		}
		sections = &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: section}, only}}
	}
	for i := 0; i+1 < len(sections.Content); i += 2 {
		name := sections.Content[i].Value
		maskConfigNode(sections.Content[i+1], configMaskKey(name), webhookKey(name))
		if asJSON {
			continue
		}
		annotateConfigNode(sections.Content[i+1], name, markers)
		if file, ok := sources[name]; ok {
			sections.Content[i].HeadComment = "from " + file
		}
	}
	if asJSON {
		var values any
		if err := sections.Decode(&values); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", label, err)
			return 1
		}
		out, _ := json.MarshalIndent(values, "", "  ")
		fmt.Println(string(out))
		return 0
	}
	if len(sections.Content) == 0 {
		fmt.Println("# no configuration loaded")
		return 0
	}
	doc, err := encodeYAML(sections)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", label, err)
		return 1
	}
	os.Stdout.Write(doc)
	return 0
}

func mappingValue(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

var configMaskWords = []string{"key", "secret", "token", "password", "passwd", "passcode", "passphrase", "credential", "authorization"}

// configMaskWholeWords are masked only as a whole word of the name, so "bypass" or "compass" stay visible.
var configMaskWholeWords = []string{"pass", "pwd"}

var nameWordBoundary = regexp.MustCompile(`([a-z0-9])([A-Z])`)

// configMaskKey matches key names whose values gebweb config hides, ignoring case, '_' and '-'.
func configMaskKey(key string) bool {
	norm := strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(key))
	for _, word := range configMaskWords {
		if strings.Contains(norm, word) {
			return true
		}
	}
	for _, part := range strings.FieldsFunc(strings.ToLower(nameWordBoundary.ReplaceAllString(key, "${1}_${2}")), func(r rune) bool {
		return r == '_' || r == '-' || r == '.'
	}) {
		for _, word := range configMaskWholeWords {
			if part == word {
				return true
			}
		}
	}
	return secretLikeKey(key)
}

// privateKeyPEM matches a PEM private key, whatever key it is stored under.
func privateKeyPEM(value string) bool {
	return strings.HasPrefix(strings.TrimSpace(value), "-----BEGIN") && strings.Contains(value, "PRIVATE KEY")
}

// maskConfigNode replaces every scalar under a secret-looking key; null and empty values stay visible.
func maskConfigNode(n *yaml.Node, secret, webhook bool) {
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			key := n.Content[i].Value
			maskConfigNode(n.Content[i+1], secret || configMaskKey(key), webhook || webhookKey(key))
		}
	case yaml.SequenceNode:
		for _, c := range n.Content {
			maskConfigNode(c, secret, webhook)
		}
	case yaml.ScalarNode:
		if (secret && n.Tag != "!!null" && n.Value != "") || privateKeyPEM(n.Value) {
			n.Value, n.Tag = "xxxxx", "!!str"
		} else if n.Tag != "!!null" && strings.Contains(n.Value, "://") {
			n.Value = maskWebhookURL(n.Value, webhook)
		}
	}
}

func webhookKey(key string) bool {
	return strings.Contains(strings.ToLower(key), "webhook")
}

// maskWebhookURL keeps only the scheme and host of a webhook URL, whose path or query is usually its secret.
func maskWebhookURL(raw string, webhook bool) string {
	u, err := url.Parse(raw)
	if err != nil {
		if webhook {
			return "xxxxx"
		}
		return raw
	}
	host := strings.ToLower(u.Hostname())
	if !webhook && !strings.HasPrefix(host, "hooks.") && !strings.Contains(strings.ToLower(u.Path), "webhook") {
		return raw
	}
	out := u.Scheme + "://"
	if u.User != nil {
		out += "xxxxx@"
	}
	out += u.Host
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		out += "/xxxxx"
	}
	return out
}

func annotateConfigNode(n *yaml.Node, path string, markers map[string]string) {
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			child := path + "." + n.Content[i].Value
			annotateConfigNode(n.Content[i+1], child, markers)
			if marker, ok := markers[child]; ok && n.Content[i+1].Kind != yaml.ScalarNode {
				n.Content[i].LineComment = marker
			}
		}
	case yaml.SequenceNode:
		for i, c := range n.Content {
			annotateConfigNode(c, path+"["+strconv.Itoa(i)+"]", markers)
		}
	case yaml.ScalarNode:
		if marker, ok := markers[path]; ok {
			n.LineComment = marker
		}
	}
}
