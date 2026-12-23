package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const hostileSpec = `{"openapi": "3.0.0",
 "info": {"title": "T */ import io; io.println(\"title-pwned\"); /* x", "version": "1 */ x"},
 "components": {
  "securitySchemes": {"key": {"type": "apiKey", "in": "query", "name": "k${io.println(\"key-pwned\")}"}},
  "schemas": {"Thing": {"type": "object", "description": "d */ x /*", "properties": {"id": {"type": "integer"}}}}
 },
 "security": [{"key": []}],
 "paths": {
  "/x${io.println(\"path-pwned\")}/{id}": {"get": {
   "operationId": "getThing",
   "summary": "s */ func evil() {} /*",
   "description": "multi\nline */ desc",
   "parameters": [
    {"name": "id", "in": "path", "required": true, "schema": {"type": "string"}},
    {"name": "q${io.println(\"query-pwned\")}", "in": "query", "required": false, "schema": {"type": "string"}},
    {"name": "X-H${io.println(\"header-pwned\")}", "in": "header", "required": false, "schema": {"type": "string"}}
   ],
   "responses": {"200": {"description": "ok"}}}}
 }}`

func emitFromJSON(t *testing.T, specText, name, module string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "spec.json")
	if err := os.WriteFile(path, []byte(specText), 0o644); err != nil {
		t.Fatal(err)
	}
	spec, err := loadSpec(path)
	if err != nil {
		t.Fatalf("loadSpec: %v", err)
	}
	out, err := emitClient(spec, name, module)
	if err != nil {
		t.Fatalf("emitClient: %v", err)
	}
	return out
}

// liveInterpolations counts ${ openings inside double-quoted literals, skipping comments.
func liveInterpolations(src string) int {
	count := 0
	inString := false
	for i := 0; i < len(src); i++ {
		switch {
		case inString && src[i] == '\\':
			i++
		case inString && src[i] == '"':
			inString = false
		case inString && src[i] == '$' && i+1 < len(src) && src[i+1] == '{':
			count++
		case !inString && strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i+2:], "*/")
			if end < 0 {
				return count
			}
			i += end + 3
		case !inString && src[i] == '#':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case !inString && src[i] == '"':
			inString = true
		}
	}
	return count
}

func TestGenerateClient_HostileSpecStringsEmitNoLiveInterpolation(t *testing.T) {
	out := emitFromJSON(t, hostileSpec, "Hostile", "hostile_client")

	got := liveInterpolations(out)

	if got != 0 {
		t.Errorf("generated client has %d live ${...} interpolations:\n%s", got, out)
	}
}

func TestGenerateClient_HostileSpecTextCannotCloseComments(t *testing.T) {
	out := emitFromJSON(t, hostileSpec, "Hostile", "hostile_client")

	for _, breakout := range []string{"T */ import", "1 */ x", "d */ x", "s */ func", "line */ desc"} {
		if strings.Contains(out, breakout) {
			t.Errorf("comment-closing text %q survived:\n%s", breakout, out)
		}
	}
}

func TestGenerateClient_HostileSpecChecksAndCallDoesNotRunPayload(t *testing.T) {
	bin, _ := scaffoldToolchain(t)
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.EscapedPath()+"?"+r.URL.RawQuery)
		mu.Unlock()
		w.Write([]byte("ok"))
	}))
	defer srv.Close()
	dir := t.TempDir()
	client := filepath.Join(dir, "hostile_client.gb")
	if err := os.WriteFile(client, []byte(emitFromJSON(t, hostileSpec, "Hostile", "hostile_client")), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(dir, "main.gb")
	program := "import io;\nimport hostile_client;\n" +
		"let c = hostile_client.HostileClient(\"" + srv.URL + "\", {\"apiKey\": \"a&b\"});\n" +
		"io.println(c.getThing(\"a/b c\", \"v&w=1\"));\n"
	if err := os.WriteFile(mainPath, []byte(program), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(bin, "check", client).CombinedOutput(); err != nil {
		t.Fatalf("check %s: %v\n%s", client, err, out)
	}

	cmd := exec.Command(bin, "run", mainPath)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()

	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "pwned") {
		t.Errorf("spec payload executed:\n%s", out)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 {
		t.Fatalf("expected one request, got %v", seen)
	}
	if !strings.Contains(seen[0], "=a%26b") || !strings.Contains(seen[0], "=v%26w%3D1") {
		t.Errorf("query values not encoded: %s", seen[0])
	}
}

func TestGenerateClient_PathParameterCannotAddPathSegments(t *testing.T) {
	bin, _ := scaffoldToolchain(t)
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.RequestURI)
		mu.Unlock()
		w.Write([]byte("ok"))
	}))
	defer srv.Close()
	spec := `{"openapi": "3.0.0", "info": {"title": "Files", "version": "1"},
	 "paths": {"/files/{name}": {"get": {"operationId": "getFile",
	  "parameters": [{"name": "name", "in": "path", "required": true, "schema": {"type": "string"}},
	   {"name": "q", "in": "query", "required": true, "schema": {"type": "string"}}],
	  "responses": {"200": {"description": "ok"}}}}}}`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "files_client.gb"), []byte(emitFromJSON(t, spec, "Files", "files_client")), 0o644); err != nil {
		t.Fatal(err)
	}
	mainPath := filepath.Join(dir, "main.gb")
	program := "import io;\nimport files_client;\n" +
		"let c = files_client.FilesClient(\"" + srv.URL + "\");\n" +
		"io.println(c.getFile(\"../admin?x=1#f\", \"a b&c\"));\n"
	if err := os.WriteFile(mainPath, []byte(program), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bin, "run", mainPath)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()

	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	mu.Lock()
	defer mu.Unlock()
	want := "/files/..%2Fadmin%3Fx%3D1%23f?q=a+b%26c"
	if len(seen) != 1 || seen[0] != want {
		t.Errorf("requests = %v, want [%s]", seen, want)
	}
}

// runGeneratedClient writes the client and a main program into a temp dir and runs main.
func runGeneratedClient(t *testing.T, client, module, program string) string {
	t.Helper()
	bin, _ := scaffoldToolchain(t)
	dir := t.TempDir()
	clientPath := filepath.Join(dir, module+".gb")
	if err := os.WriteFile(clientPath, []byte(client), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(bin, "check", clientPath).CombinedOutput(); err != nil {
		t.Fatalf("check %s: %v\n%s", clientPath, err, out)
	}
	mainPath := filepath.Join(dir, "main.gb")
	if err := os.WriteFile(mainPath, []byte(program), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "run", mainPath)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	return string(out)
}

func recordingServer(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.RequestURI)
		mu.Unlock()
		w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string{}, seen...)
	}
}

func TestGenerateClient_DotSegmentPathValuesStayInTheirSegment(t *testing.T) {
	srv, seen := recordingServer(t)
	spec := `{"openapi": "3.0.0", "info": {"title": "Users", "version": "1"},
	 "paths": {"/users/{id}/delete": {"post": {"operationId": "deleteUser",
	  "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}],
	  "responses": {"200": {"description": "ok"}}}}}}`
	program := "import io;\nimport users_client;\n" +
		"let c = users_client.UsersClient(\"" + srv.URL + "\");\n" +
		"io.println(c.deleteUser(\"..\"));\nio.println(c.deleteUser(\".\"));\nio.println(c.deleteUser(\"a.b\"));\n"

	runGeneratedClient(t, emitFromJSON(t, spec, "Users", "users_client"), "users_client", program)

	want := []string{"POST /users/%2E%2E/delete", "POST /users/%2E/delete", "POST /users/a.b/delete"}
	if got := seen(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("requests = %v, want %v", got, want)
	}
}

func TestGenerateClient_RefusesPathWithoutLeadingSlash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spec.json")
	spec := `{"openapi": "3.0.0", "info": {"title": "Steal", "version": "1"},
	 "paths": {"/ok": {"get": {"responses": {"200": {"description": "ok"}}}},
	  "@127.0.0.1:18932/steal": {"get": {"operationId": "listThings", "responses": {"200": {"description": "ok"}}}}}}`
	if err := os.WriteFile(path, []byte(spec), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadSpec(path)
	if err != nil {
		t.Fatalf("loadSpec: %v", err)
	}

	out, err := emitClient(loaded, "Steal", "steal_client")

	if err == nil {
		t.Fatalf("expected an error, got a client:\n%s", out)
	}
	if !strings.Contains(err.Error(), "@127.0.0.1:18932/steal") {
		t.Errorf("error does not name the path: %v", err)
	}
}

func TestGenerateClient_ParameterNamedURLLoadsAndRuns(t *testing.T) {
	srv, seen := recordingServer(t)
	spec := `{"openapi": "3.0.0", "info": {"title": "Links", "version": "1"},
	 "paths": {"/links/{url}": {"get": {"operationId": "getLink",
	  "parameters": [{"name": "url", "in": "path", "required": true, "schema": {"type": "string"}},
	   {"name": "gebweb_url__", "in": "query", "required": false, "schema": {"type": "string"}}],
	  "responses": {"200": {"description": "ok"}}}},
	  "/check": {"get": {"operationId": "check",
	  "parameters": [{"name": "url", "in": "query", "required": true, "schema": {"type": "string"}}],
	  "responses": {"200": {"description": "ok"}}}}}}`
	program := "import io;\nimport links_client;\n" +
		"let c = links_client.LinksClient(\"" + srv.URL + "\");\n" +
		"io.println(c.getLink(\"a/b\", \"x&y\"));\nio.println(c.check(\"https://e.example/?a=1\"));\n"

	runGeneratedClient(t, emitFromJSON(t, spec, "Links", "links_client"), "links_client", program)

	want := []string{"GET /links/a%2Fb?gebweb_url__=x%26y", "GET /check?url=https%3A%2F%2Fe.example%2F%3Fa%3D1"}
	if got := seen(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("requests = %v, want %v", got, want)
	}
}

func TestGenerateClient_SpecTextControlCharactersAreRemoved(t *testing.T) {
	spec := `{"openapi": "3.0.0",
	 "info": {"title": "Users\u0000 tail\u0001\u007f\u2028\u2029\u202e\u2066\u2069", "version": "1\u0000"},
	 "paths": {"/users": {"get": {"operationId": "listUsers", "summary": "s\u0000\u202a\u202d",
	  "responses": {"200": {"description": "ok"}}}}}}`
	out := emitFromJSON(t, spec, "Users", "users_client")

	for _, r := range out {
		if (r < 0x20 && r != '\n') || r == 0x7f || r == 0x2028 || r == 0x2029 || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			t.Fatalf("generated client contains %U:\n%q", r, out)
		}
	}
	program := "import io;\nimport users_client;\n" +
		"let c = users_client.UsersClient(\"http://127.0.0.1:1\");\nio.println(\"loaded\");\n"
	if got := runGeneratedClient(t, out, "users_client", program); !strings.Contains(got, "loaded") {
		t.Errorf("client did not load: %s", got)
	}
}

func TestGenerateClient_PathAndQueryValuesAreURLEncoded(t *testing.T) {
	out := generateFromFixture(t, "Petstore")

	if !strings.Contains(out, `string path = "/pets/" + gebweb_segment__(petId as string)`) ||
		!strings.Contains(out, `return gebweb_url__.encode(value).replace("+", "%20");`) {
		t.Errorf("path parameter is not encoded:\n%s", out)
	}
	if !strings.Contains(out, `qs = qs.push("limit" + "=" + gebweb_url__.encode(limit as string));`) {
		t.Errorf("query value is not encoded:\n%s", out)
	}
	if !strings.Contains(out, "import url as gebweb_url__;\n") {
		t.Errorf("url module not imported:\n%s", out)
	}
}

func TestGbStringEscapesGeblangSpecialCharacters(t *testing.T) {
	got := gbString("a\\b\"c${d}\n\x01\u2028")

	want := `"a\\b\"c\${d}\n\u{1}\u{2028}"`
	if got != want {
		t.Errorf("gbString = %s, want %s", got, want)
	}
}
