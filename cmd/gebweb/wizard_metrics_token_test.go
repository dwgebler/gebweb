package main

import (
	"strings"
	"testing"
)

func TestWorkerMetricsSectionReadsTheOpsTokenWithTokenAuth(t *testing.T) {
	opts := newOptions{typ: "worker", auth: "token", db: "sqlite", services: services{"jobs": ""}}

	content := workerServicesContent(opts)

	if !strings.Contains(content, "metrics:\n  path: /metrics\n  token: \"%ops.token%\"\n") {
		t.Errorf("metrics section does not read ops.token:\n%s", content)
	}
}

func TestWorkerMetricsSectionHasNoTokenWithoutTokenAuth(t *testing.T) {
	opts := newOptions{typ: "worker", db: "sqlite", services: services{"jobs": ""}}

	content := workerServicesContent(opts)

	if strings.Contains(content, "%ops.token%") {
		t.Errorf("metrics section names ops.token without token auth:\n%s", content)
	}
}

func TestWorkerMetricsSectionAllowsLoopbackWithoutTokenAuth(t *testing.T) {
	opts := newOptions{typ: "worker", db: "sqlite", services: services{"jobs": ""}}

	content := workerServicesContent(opts)

	if !strings.Contains(content, "metrics:\n  path: /metrics\n  ## Outside dev and test, only these addresses may read /metrics.\n  ## With a reverse proxy on this host, set server.trustedProxies, or\n  ## 127.0.0.1 admits every client the proxy forwards.\n  allowIps: [\"127.0.0.1\"]\n") {
		t.Errorf("metrics section does not allow loopback:\n%s", content)
	}
}

func TestWorkerMetricsSectionWithTokenAuthHasNoAllowIps(t *testing.T) {
	opts := newOptions{typ: "worker", auth: "token", db: "sqlite", services: services{"jobs": ""}}

	content := workerServicesContent(opts)

	if strings.Contains(content, "allowIps") {
		t.Errorf("token-auth metrics section also allows addresses:\n%s", content)
	}
}
