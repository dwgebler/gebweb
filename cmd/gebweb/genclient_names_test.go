package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestGenerateClient_ImportsOnlyWhatTheClientUses(t *testing.T) {
	bin, _ := scaffoldToolchain(t)
	specs := map[string]string{
		"text_only": `{"openapi": "3.0.0", "info": {"title": "Ping", "version": "1"},
		 "paths": {"/ping": {"get": {"operationId": "ping", "responses": {"200": {"description": "ok"}}}}}}`,
		"no_paths": `{"openapi": "3.0.0", "info": {"title": "Empty", "version": "1"}, "paths": {}}`,
		"query_key_no_paths": `{"openapi": "3.0.0", "info": {"title": "Keyed", "version": "1"},
		 "components": {"securitySchemes": {"k": {"type": "apiKey", "in": "query", "name": "key"}}}, "paths": {}}`,
		"text_body": `{"openapi": "3.0.0", "info": {"title": "Notes", "version": "1"},
		 "paths": {"/notes": {"post": {"operationId": "addNote",
		  "requestBody": {"required": true, "content": {"text/plain": {"schema": {"type": "string"}}}},
		  "responses": {"204": {"description": "done"}}}}}}`,
		"json_return": `{"openapi": "3.0.0", "info": {"title": "Count", "version": "1"},
		 "paths": {"/count": {"get": {"operationId": "count",
		  "responses": {"200": {"description": "ok", "content": {"application/json": {"schema": {"type": "integer"}}}}}}}}}`,
	}
	for name, spec := range specs {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "api_client.gb")
			if err := os.WriteFile(path, []byte(emitFromJSON(t, spec, "Api", "api_client")), 0o644); err != nil {
				t.Fatal(err)
			}

			out, err := exec.Command(bin, "check", "--strict", path).CombinedOutput()

			if err != nil {
				t.Errorf("check --strict: %v\n%s", err, out)
			}
		})
	}
}

type recordedRequest struct {
	uri     string
	headers http.Header
	body    string
}

func fullRecordingServer(t *testing.T, response string) (*httptest.Server, func() []recordedRequest) {
	t.Helper()
	var mu sync.Mutex
	var seen []recordedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, recordedRequest{uri: r.Method + " " + r.RequestURI, headers: r.Header.Clone(), body: string(body)})
		mu.Unlock()
		w.Write([]byte(response))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []recordedRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]recordedRequest{}, seen...)
	}
}

const clashSpec = `{"openapi": "3.0.0", "info": {"title": "Clash", "version": "1"},
 "components": {"schemas": {"Pet": {"type": "object", "properties": {"id": {"type": "integer"}}}}},
 "paths": {"/items/{path}/{type}": {"post": {"operationId": "search",
  "parameters": [
   {"name": "path", "in": "path", "required": true, "schema": {"type": "string"}},
   {"name": "type", "in": "path", "required": true, "schema": {"type": "string"}},
   {"name": "query", "in": "query", "required": true, "schema": {"type": "string"}},
   {"name": "qs", "in": "query", "required": true, "schema": {"type": "string"}},
   {"name": "requestUrl", "in": "query", "required": true, "schema": {"type": "string"}},
   {"name": "a-b", "in": "query", "required": true, "schema": {"type": "string"}},
   {"name": "aB", "in": "query", "required": true, "schema": {"type": "string"}},
   {"name": "aB2", "in": "query", "required": true, "schema": {"type": "string"}},
   {"name": "json", "in": "query", "required": true, "schema": {"type": "string"}},
   {"name": "Pet", "in": "query", "required": true, "schema": {"type": "string"}},
   {"name": "body", "in": "query", "required": true, "schema": {"type": "string"}},
   {"name": "headers", "in": "header", "required": true, "schema": {"type": "string"}},
   {"name": "extra", "in": "header", "required": true, "schema": {"type": "string"}},
   {"name": "r", "in": "header", "required": true, "schema": {"type": "string"}},
   {"name": "bodyStr", "in": "header", "required": true, "schema": {"type": "string"}},
   {"name": "http", "in": "header", "required": true, "schema": {"type": "string"}}
  ],
  "requestBody": {"required": true, "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Pet"}}}},
  "responses": {"200": {"description": "ok", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Pet"}}}}}}}}}`

func TestGenerateClient_ParametersNamedLikeGeneratedNamesKeepTheirWireNames(t *testing.T) {
	srv, seen := fullRecordingServer(t, `{"id": 9}`)
	program := "import io;\nimport clash_client;\n" +
		"let c = clash_client.ClashClient(\"" + srv.URL + "\");\n" +
		"let pet = clash_client.Pet();\npet.id = 5;\n" +
		"let got = c.search(\"P\", \"T\", \"q1\", \"q2\", \"q3\", \"q4\", \"q5\", \"q6\", \"q7\", \"q8\", \"q9\", " +
		"\"h1\", \"h2\", \"h3\", \"h4\", \"h5\", pet);\nio.println(got.id);\n"

	out := runGeneratedClient(t, emitFromJSON(t, clashSpec, "Clash", "clash_client"), "clash_client", program)

	if strings.TrimSpace(out) != "9" {
		t.Errorf("response not decoded: %q", out)
	}
	got := seen()
	if len(got) != 1 {
		t.Fatalf("requests = %v, want one", got)
	}
	wantURI := "POST /items/P/T?query=q1&qs=q2&requestUrl=q3&a-b=q4&aB=q5&aB2=q6&json=q7&Pet=q8&body=q9"
	if got[0].uri != wantURI {
		t.Errorf("uri = %s, want %s", got[0].uri, wantURI)
	}
	for name, want := range map[string]string{"Headers": "h1", "Extra": "h2", "R": "h3", "Bodystr": "h4", "Http": "h5", "Content-Type": "application/json"} {
		if v := got[0].headers.Get(name); v != want {
			t.Errorf("header %s = %q, want %q", name, v, want)
		}
	}
	if strings.ReplaceAll(got[0].body, " ", "") != `{"id":5}` {
		t.Errorf("body = %s", got[0].body)
	}
}

func TestGenerateClient_ClashingParameterNamesGetNumberedIdentifiers(t *testing.T) {
	out := emitFromJSON(t, clashSpec, "Clash", "clash_client")

	want := "func search(string path2, string type2, string query2, string qs2, string requestUrl2, string aB, string aB3, " +
		"string aB2, string json2, string Pet2, string body2, string headers2, string extra2, string r2, string bodyStr2, string http2, Pet body): Pet {"
	if !strings.Contains(out, want) {
		t.Errorf("missing signature %q in:\n%s", want, out)
	}
}

func TestGenerateClient_ValuesCannotFormDotSegmentsWithTemplateText(t *testing.T) {
	srv, seen := recordingServer(t)
	spec := `{"openapi": "3.0.0", "info": {"title": "Dots", "version": "1"},
	 "paths": {
	  "/x/.{ext}": {"get": {"operationId": "ext", "parameters": [{"name": "ext", "in": "path", "required": true, "schema": {"type": "string"}}],
	   "responses": {"200": {"description": "ok"}}}},
	  "/y/{a}{b}": {"get": {"operationId": "pair", "parameters": [{"name": "a", "in": "path", "required": true, "schema": {"type": "string"}},
	   {"name": "b", "in": "path", "required": true, "schema": {"type": "string"}}], "responses": {"200": {"description": "ok"}}}},
	  "/z/{a}.{b}/end": {"get": {"operationId": "dotted", "parameters": [{"name": "a", "in": "path", "required": true, "schema": {"type": "string"}},
	   {"name": "b", "in": "path", "required": true, "schema": {"type": "string"}}], "responses": {"200": {"description": "ok"}}}},
	  "/w/./{id}": {"get": {"operationId": "literal", "parameters": [{"name": "id", "in": "path", "required": true, "schema": {"type": "string"}}],
	   "responses": {"200": {"description": "ok"}}}}}}`
	program := "import io;\nimport dots_client;\n" +
		"let c = dots_client.DotsClient(\"" + srv.URL + "\");\n" +
		"c.ext(\"\");\nc.ext(\".\");\nc.ext(\"txt\");\n" +
		"c.pair(\".\", \".\");\nc.pair(\"\", \".\");\nc.pair(\".\", \"\");\nc.pair(\"a\", \".\");\n" +
		"c.dotted(\"\", \"\");\nc.dotted(\"a\", \"b\");\nc.dotted(\".\", \"\");\n" +
		"c.literal(\"v\");\nio.println(\"done\");\n"

	runGeneratedClient(t, emitFromJSON(t, spec, "Dots", "dots_client"), "dots_client", program)

	want := []string{
		"GET /x/%2E", "GET /x/%2E%2E", "GET /x/.txt",
		"GET /y/%2E%2E", "GET /y/%2E", "GET /y/%2E", "GET /y/a%2E",
		"GET /z/%2E/end", "GET /z/a.b/end", "GET /z/%2E%2E/end",
		"GET /w/./v",
	}
	if got := seen(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("requests =\n%v\nwant\n%v", got, want)
	}
}
