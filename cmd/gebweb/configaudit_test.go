package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const auditServices = `parameters:
  api.key: "%env(STRIPE_KEY)%"
  partner.token: "plain-token-value"
  signing:
    keys: ["key-one-value", "%env(KEY_TWO)%"]
  maxTokens: 400
csrf:
  secret: "%env(CSRF_SECRET:-dev-csrf-default)%"
session:
  secret: "%secret(SESSION_SECRET)%"
mailer:
  password: 12345
  username: "app"
securitySchemes:
  apiKey:
    type: apiKey
    name: X-API-Key
llm:
  api_key: ""
`

func TestSecretLikeKeys(t *testing.T) {
	for _, key := range []string{"secret", "csrfSecret", "PASSWORD", "db_passwd", "apiKey", "api_key", "API-KEY", "secretKey", "accessKey", "token", "githubToken", "privateKey", "stateSecret", "keys"} {
		if !secretLikeKey(key) {
			t.Errorf("%s should be secret-like", key)
		}
	}
	for _, key := range []string{"maxTokens", "keyFile", "tokenTtl", "username", "key", "monkeys", "secrets"} {
		if secretLikeKey(key) {
			t.Errorf("%s should not be secret-like", key)
		}
	}
}

func TestBuildWarnsOnLiteralSecretsAndKeyFilesWithoutValues(t *testing.T) {
	root := t.TempDir()
	chdir(t, root)
	writeFile(t, root, "config/services.yaml", auditServices)
	writeFile(t, root, "config/tls/server.pem", "-----BEGIN PRIVATE KEY-----\nMIIpem-body-value\n-----END PRIVATE KEY-----\n")
	writeFile(t, root, "config/.env.prod", "TOKEN=dotenv-body-value\n")
	writeFile(t, root, "config/secrets/prod.key", "store-key-value")
	writeFile(t, root, "config/secrets/prod/API.enc", "ciphertext\n")

	_, skipped, err := stageConfig(filepath.Join(stageDir, "config"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(skipped, []string{"config/secrets/prod.key"}) {
		t.Fatalf("skipped = %v", skipped)
	}
	staged, err := stagedConfigFiles(filepath.Join(stageDir, "config"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"config/.env.prod", "config/secrets/prod/API.enc", "config/services.yaml", "config/tls/server.pem"}; !reflect.DeepEqual(staged, want) {
		t.Fatalf("staged = %v, want %v", staged, want)
	}
	warnings, err := buildSecretWarnings(staged)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(warnings, "\n")
	for _, want := range []string{
		"config/.env.prod looks like a key, certificate or environment file",
		"config/tls/server.pem looks like a key, certificate or environment file",
		"config/services.yaml: parameters.partner.token holds a literal value that is embedded in the binary",
		"config/services.yaml: parameters.signing.keys holds a literal value",
		"config/services.yaml: mailer.password holds a literal value",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing warning %q in:\n%s", want, joined)
		}
	}
	if len(warnings) != 5 {
		t.Errorf("want 5 warnings, got:\n%s", joined)
	}
	for _, value := range []string{"plain-token-value", "key-one-value", "12345", "pem-body-value", "dotenv-body-value", "store-key-value", "dev-csrf-default", "X-API-Key"} {
		if strings.Contains(joined, value) {
			t.Errorf("a warning printed the value %q", value)
		}
	}
}

func TestDoctorSecretChecks(t *testing.T) {
	root := t.TempDir()
	chdir(t, root)
	writeFile(t, root, "config/services.yaml", auditServices)
	writeFile(t, root, "config/secrets/prod/PRESENT.enc", "x\n")
	writeFile(t, root, "config/services_prod.yaml", "parameters:\n  present: \"%secret(PRESENT)%\"\n  absent: \"%secret(ABSENT)%\"\n  typed: \"%env(int:POOL_SIZE)%\"\n  defaulted: \"%env(OPTIONAL:-x)%\"\n  fromFile: \"%env(FROM_FILE)%\"\n")
	writeFile(t, root, "mounted", "file-value\n")
	values := map[string]string{"KEY_TWO": "set", "FROM_FILE_FILE": filepath.Join(root, "mounted")}

	warnings := doctorSecretWarnings(values)

	joined := strings.Join(warnings, "\n")
	for _, want := range []string{
		"config/services.yaml: parameters.partner.token holds a literal value",
		"config/services.yaml: csrf.secret has a :- default; a secret should fail when it is missing",
		"parameters reference values that are not set: env POOL_SIZE, env STRIPE_KEY, secret ABSENT",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
	if strings.Count(joined, "parameters reference") != 1 {
		t.Errorf("missing references must share one warning:\n%s", joined)
	}
	for _, value := range []string{"plain-token-value", "dev-csrf-default", "file-value", "key-one-value"} {
		if strings.Contains(joined, value) {
			t.Errorf("doctor printed the value %q", value)
		}
	}
	values["GEBWEB_ENV"] = "dev"
	if joined := strings.Join(doctorSecretWarnings(values), "\n"); strings.Contains(joined, "ABSENT") || !strings.Contains(joined, "env STRIPE_KEY") {
		t.Errorf("the dev environment must not read the prod overlay:\n%s", joined)
	}
}

func TestDoctorFlagsTrackedKeyFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	chdir(t, root)
	writeFile(t, root, "config/services.yaml", "parameters: {}\n")
	writeFile(t, root, "config/secrets/prod.key", "k")
	writeFile(t, root, "config/secrets.key", "k")
	if keys, ok := trackedKeyFiles(); ok || keys != nil {
		t.Fatalf("outside a repository: %v %v", keys, ok)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "config/services.yaml", "config/secrets/prod.key"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	joined := strings.Join(doctorSecretWarnings(map[string]string{}), "\n")
	if !strings.Contains(joined, "config/secrets/prod.key is tracked by git") || strings.Contains(joined, "config/secrets.key is tracked") {
		t.Fatalf("warnings:\n%s", joined)
	}
}

func TestDoctorStaticStrictFailsOnSecretWarnings(t *testing.T) {
	bin, _ := scaffoldToolchain(t)
	root := t.TempDir()
	chdir(t, root)
	t.Setenv("GEBLANG_BIN", bin)
	writeFile(t, root, "geblang.yaml", "name: app\nversion: 1.0.0\nsource: src\n")
	writeFile(t, root, "src/main.gb", "import io;\nio.println(\"x\");\n")
	writeFile(t, root, "config/services.yaml", "csrf:\n  secret: \"literal-csrf-value\"\n")
	var out strings.Builder
	if code := doctorTo(&out, []string{"--static"}); code != 0 || !strings.Contains(out.String(), "warning: config/services.yaml: csrf.secret holds a literal value") {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	out.Reset()
	if code := doctorTo(&out, []string{"--static", "--strict"}); code != 1 || strings.Contains(out.String(), "literal-csrf-value") {
		t.Fatalf("strict exit %d:\n%s", code, out.String())
	}
	if err := os.WriteFile("config/services.yaml", []byte("csrf:\n  secret: \"%env(CSRF_SECRET)%\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := doctorTo(&out, []string{"--static", "--strict"}); code != 0 || strings.Contains(out.String(), "warning") {
		t.Fatalf("clean strict exit %d:\n%s", code, out.String())
	}
}
