package main

import (
	"strings"
	"testing"
)

const webhookAndDSNConfig = `parameters:
  slack.webhookUrl: "%env(SLACK_HOOK)%"
  alerts:
    WEBHOOK_URL: "https://alerts.example.com/notify/abc-path-secret?sig=query-secret-1"
  discord.url: "https://discord.com/api/webhooks/123/discord-token-xyz"
  teams.url: "https://hooks.example.net/T0/B0/teams-token-777"
  mysql.dsn: "%env(MYSQL_DSN)%"
  pg.dsn: "host=db user=app password=kw-secret-4 dbname=shop"
  site.url: "https://www.example.com/about/team"
  contact: "ops@example.com"
`

func TestConfigCommand_MasksWebhookURLPathsAndSchemelessDSNPasswords(t *testing.T) {
	appCommandProject(t, webhookAndDSNConfig)
	t.Setenv("SLACK_HOOK", "https://hooks.slack.com/services/T000/B000/slack-secret-42")
	t.Setenv("MYSQL_DSN", "app:mysql-pass-9@tcp(db.internal:3306)/shop")

	for _, args := range [][]string{nil, {"--json"}} {
		out := captureStdout(t, func() int { return runConfig(args) })

		for _, leaked := range []string{"slack-secret-42", "abc-path-secret", "query-secret-1", "discord-token-xyz", "teams-token-777", "mysql-pass-9", "kw-secret-4"} {
			if strings.Contains(out, leaked) {
				t.Errorf("config %v output leaks %q:\n%s", args, leaked, out)
			}
		}
		for _, kept := range []string{"https://hooks.slack.com/xxxxx", "https://alerts.example.com/xxxxx", "https://discord.com/xxxxx", "tcp(db.internal:3306)/shop", "https://www.example.com/about/team", "ops@example.com"} {
			if !strings.Contains(out, kept) {
				t.Errorf("config %v output lacks %q:\n%s", args, kept, out)
			}
		}
	}
}

func TestMaskWebhookURL_KeepsSchemeAndHostOnly(t *testing.T) {
	cases := map[string]string{
		"https://hooks.slack.com/services/T/B/x": "https://hooks.slack.com/xxxxx",
		"https://u:p@hooks.example.com/a":        "https://xxxxx@hooks.example.com/xxxxx",
		"https://example.com/api/WebHooks/1/t":   "https://example.com/xxxxx",
		"https://example.com/docs":               "https://example.com/docs",
		"https://hooks.example.com":              "https://hooks.example.com",
	}
	for raw, want := range cases {
		if got := maskWebhookURL(raw, false); got != want {
			t.Errorf("maskWebhookURL(%q) = %q, want %q", raw, got, want)
		}
	}
	if got := maskWebhookURL("https://example.com/notify/secret", true); got != "https://example.com/xxxxx" {
		t.Errorf("under a webhook key: %q", got)
	}
}

const passAndPemConfig = `parameters:
  db.pwd: "pwd-secret-22"
  smtp.pass: "pass-secret-23"
  smtpPass: "pass-secret-24"
  tls.passphrase: "phrase-secret-25"
  signer.material: "-----BEGIN PRIVATE KEY-----MIIpem20-----END PRIVATE KEY-----"
  signer.ec: "-----BEGIN EC PRIVATE KEY-----MIIec21"
  signer.cert: "-----BEGIN CERTIFICATE-----MIIcert-visible"
  pg.dsn: "host=db user=app pwd=pgpass4 dbname=shop"
  odbc.dsn: "Server=db;Uid=app;Pwd=odbcpass5;"
  redis.url: "redis://cache:6379/0?pwd=redispass6"
  bypass: "bypass-visible"
  compass: "compass-visible"
`

func TestConfigCommand_MasksPassAndPwdNamesPrivateKeysAndPwdParameters(t *testing.T) {
	appCommandProject(t, passAndPemConfig)

	for _, args := range [][]string{nil, {"--json"}} {
		out := captureStdout(t, func() int { return runConfig(args) })

		for _, leaked := range []string{"pwd-secret-22", "pass-secret-23", "pass-secret-24", "phrase-secret-25", "MIIpem20", "MIIec21", "pgpass4", "odbcpass5", "redispass6"} {
			if strings.Contains(out, leaked) {
				t.Errorf("config %v output leaks %q:\n%s", args, leaked, out)
			}
		}
		for _, kept := range []string{"MIIcert-visible", "bypass-visible", "compass-visible", "redis://cache:6379/0?pwd=xxxxx"} {
			if !strings.Contains(out, kept) {
				t.Errorf("config %v output lacks %q:\n%s", args, kept, out)
			}
		}
	}
}

func TestConfigMaskKey_MatchesPassAndPwdOnlyAsWholeWords(t *testing.T) {
	for _, name := range []string{"pass", "pwd", "dbPass", "SMTP_PASS", "db.pwd", "dbPwd", "passphrase", "keyPassphrase"} {
		if !configMaskKey(name) {
			t.Errorf("configMaskKey(%q) = false", name)
		}
	}
	for _, name := range []string{"bypass", "compass", "passthrough"} {
		if configMaskKey(name) {
			t.Errorf("configMaskKey(%q) = true", name)
		}
	}
}
