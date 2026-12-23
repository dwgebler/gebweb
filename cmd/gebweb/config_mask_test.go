package main

import (
	"strings"
	"testing"
)

const credentialConfig = `parameters:
  app.signingKey: "%env(SIGNING_KEY)%"
  app.credentials: "%env(CREDS)%"
  app.region: eu
  app.upstream:
    nested:
      clientToken: "%env(CTOKEN)%"
      x_pass_code: "%env(PCODE)%"
      Private-Key-Pem: "%env(PEM)%"
      label: upstream
database:
  url: "%env(DATABASE_URL)%"
httpClients:
  upstream:
    baseUrl: "https://api.example.com"
    headers:
      Authorization: "%env(AUTH_HEADER)%"
      Accept: application/json
`

func TestConfigCommand_MasksCredentialNamedKeysAtAnyDepth(t *testing.T) {
	appCommandProject(t, credentialConfig)
	for name, value := range map[string]string{
		"SIGNING_KEY":  "sk-signing-123",
		"CREDS":        "cred-789",
		"CTOKEN":       "ctok-456",
		"PCODE":        "passcode-321",
		"PEM":          "pem-body-654",
		"AUTH_HEADER":  "Bearer bearer-987",
		"DATABASE_URL": "postgres://app:dbpass-555@db.internal/app",
	} {
		t.Setenv(name, value)
	}

	for _, args := range [][]string{nil, {"--json"}} {
		out := captureStdout(t, func() int { return runConfig(args) })

		for _, leaked := range []string{"sk-signing-123", "cred-789", "ctok-456", "passcode-321", "pem-body-654", "bearer-987", "dbpass-555"} {
			if strings.Contains(out, leaked) {
				t.Errorf("config %v output leaks %q:\n%s", args, leaked, out)
			}
		}
		for _, kept := range []string{"eu", "upstream", "application/json", "https://api.example.com", "db.internal"} {
			if !strings.Contains(out, kept) {
				t.Errorf("config %v output lacks %q:\n%s", args, kept, out)
			}
		}
	}
}

func TestConfigMaskKey_MatchesCredentialWordsAnywhereInTheName(t *testing.T) {
	for _, name := range []string{"signingKey", "apiKey", "keys", "KEY_ID", "credentials", "clientToken", "dbPassword", "passwd", "pass-code", "Authorization", "proxyAuthorization", "stateSecret", "secretAccess"} {
		if !configMaskKey(name) {
			t.Errorf("configMaskKey(%q) = false", name)
		}
	}
	for _, name := range []string{"region", "url", "baseUrl", "from", "label", "timeoutMs", "auth", "user"} {
		if configMaskKey(name) {
			t.Errorf("configMaskKey(%q) = true", name)
		}
	}
}
