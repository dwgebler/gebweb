package main

import (
	"bufio"
	"maps"
	"os"
	"strings"
	"testing"
)

func TestParseWith_AcceptsNamesVariantsAndAll(t *testing.T) {
	cases := []struct {
		specs []string
		want  services
	}{
		{[]string{"redis"}, services{"redis": ""}},
		{[]string{"broker"}, services{"broker": "rabbitmq"}},
		{[]string{"broker=kafka, mailer=ses"}, services{"broker": "kafka", "mailer": "ses"}},
		{[]string{"connections"}, services{"connections": "reporting"}},
		{[]string{"connections=audit+billing_2"}, services{"connections": "audit+billing_2"}},
		{[]string{"logging"}, services{"logging": "text:stdout"}},
		{[]string{"logging=json"}, services{"logging": "json:stdout"}},
		{[]string{"logging=syslog"}, services{"logging": "text:syslog"}},
		{[]string{"logging=json:cloudwatch"}, services{"logging": "json:cloudwatch"}},
		{[]string{"jobs", "storage=s3"}, services{"jobs": "", "storage": "s3"}},
	}
	for _, c := range cases {
		got := services{}

		for _, spec := range c.specs {
			if err := parseWith(spec, got); err != nil {
				t.Fatalf("%v: %v", c.specs, err)
			}
		}

		if !maps.Equal(got, c.want) {
			t.Errorf("%v: got %v, want %v", c.specs, got, c.want)
		}
	}
}

func TestParseWith_AllKeepsAnExplicitVariant(t *testing.T) {
	got := services{}

	err := parseWith("broker=sqs,all", got)

	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(serviceGroups) {
		t.Errorf("all chose %d services, want %d: %v", len(got), len(serviceGroups), got)
	}
	if got["broker"] != "sqs" || got["mailer"] != "log" || got["llm"] != "anthropic" {
		t.Errorf("all overrode a variant or missed a default: %v", got)
	}
}

func TestParseWith_RejectsUnknownServicesAndVariants(t *testing.T) {
	cases := map[string]string{
		"cache":                   `unknown service "cache"`,
		"broker=nats":             `unknown broker variant "nats"`,
		"redis=cluster":           "service redis takes no variant",
		"connections=default":     `connection name "default"`,
		"connections=Audit":       `connection name "Audit"`,
		"connections=audit+audit": `connection "audit" is listed twice`,
		"logging=xml":             `unknown log sink "xml"`,
		"logging=xml:stdout":      `unknown log format "xml"`,
		"logging=json:kafka":      `unknown log sink "kafka"`,
	}
	for spec, want := range cases {
		err := parseWith(spec, services{})

		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want an error containing %q", spec, err, want)
		}
	}
}

func TestRunNew_WithRejectsAnUnknownServiceBeforeScaffolding(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--yes", "--with", "redis,queue"})

	if code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
	if fileExists("proj") {
		t.Fatal("an invalid --with still scaffolded the project")
	}
}

func TestCompleteServices_AddsWhatAServiceNeeds(t *testing.T) {
	cases := []struct {
		typ  string
		with services
		want services
	}{
		{"app", services{"auth": ""}, services{"auth": "", "mailer": "log"}},
		{"app", services{"auth": "", "mailer": "smtp"}, services{"auth": "", "mailer": "smtp"}},
		{"api", services{"auth": ""}, services{"auth": ""}},
		{"api", services{"scheduler": ""}, services{"scheduler": "", "jobs": ""}},
	}
	for _, c := range cases {
		opts := newOptions{typ: c.typ, services: maps.Clone(c.with)}

		completeServices(&opts)

		if !maps.Equal(opts.services, c.want) {
			t.Errorf("%s %v: got %v, want %v", c.typ, c.with, opts.services, c.want)
		}
	}
}

func TestPromptServices_DecliningTheGateChoosesNothing(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("n\n"))

	got := promptServices(r, mustType(t, "app"))

	if len(got) != 0 {
		t.Fatalf("got %v, want none", got)
	}
}

func TestPromptServices_AsksEachGroupAndItsVariant(t *testing.T) {
	answers := []string{
		"y",                  // more services
		"y", "audit+billing", // connections
		"n",          // redis
		"n",          // jobs
		"y",          // scheduler
		"y", "kafka", // broker
		"y", "json", "file", // logging
		"n", // mailer
		"n", // storage
		"n", // llm
		"n", // secrets
		"y", // metrics
		"n", // i18n
	}
	r := bufio.NewReader(strings.NewReader(strings.Join(answers, "\n") + "\n"))

	got := promptServices(r, mustType(t, "app"))

	want := services{"connections": "audit+billing", "scheduler": "", "broker": "kafka", "logging": "json:file", "metrics": ""}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestRunNew_DockerRunsTheBackingServicesAndWorkers(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--type", "api", "--db", "postgres", "--docker", "--yes", "--with", "connections=audit,jobs,broker=sqs,mailer=smtp,storage=s3,redis"})

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	compose := readFile(t, "proj/compose.yaml")
	for _, want := range []string{
		"  worker:\n    build: .\n    entrypoint: [\"/worker\"]\n",
		"  messaging-worker:\n    build: .\n    entrypoint: [\"/worker\", \"--messaging-only\"]\n",
		"      DATABASE_AUDIT_URL: \"postgres://${POSTGRES_USER:-app}:${POSTGRES_PASSWORD:-app}@db:5432/audit?sslmode=disable\"\n",
		"      REDIS_URL: \"redis://redis:6379/0\"\n",
		"      SQS_QUEUE_URL: \"http://localstack:4566/000000000000/events\"\n",
		"      MAILER_URL: \"smtp://mailpit:1025?requireTLS=false\"\n",
		"      minio-init:\n        condition: service_completed_successfully\n",
		"  redis:\n    image: redis:7\n",
		"  localstack:\n",
		"  mailpit:\n",
		"  minio:\n",
		"      - ./docker/initdb:/docker-entrypoint-initdb.d:ro\n",
	} {
		if !strings.Contains(compose, want) {
			t.Errorf("compose.yaml lacks %q:\n%s", want, compose)
		}
	}
	if got := readFile(t, "proj/docker/initdb/01-databases.sql"); !strings.Contains(got, "CREATE DATABASE audit;\n") {
		t.Errorf("initdb script:\n%s", got)
	}
	info, err := os.Stat("proj/docker/localstack/create-queue.sh")
	if err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("the localstack init script must exist and be executable: %v", err)
	}
	if dockerfile := readFile(t, "proj/Dockerfile"); !strings.Contains(dockerfile, "COPY build/worker /worker\n") {
		t.Errorf("Dockerfile does not copy the worker:\n%s", dockerfile)
	}
}

func TestRunNew_DockerWithoutServicesStaysUnchanged(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--type", "api", "--db", "sqlite", "--docker", "--yes"})

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	compose := readFile(t, "proj/compose.yaml")
	for _, unwanted := range []string{"worker", "redis", "minio", "initdb"} {
		if strings.Contains(compose, unwanted) {
			t.Errorf("compose.yaml mentions %q without services:\n%s", unwanted, compose)
		}
	}
	if fileExists("proj/docker") || strings.Contains(readFile(t, "proj/Dockerfile"), "worker") {
		t.Error("a project without services got worker or init files")
	}
}
