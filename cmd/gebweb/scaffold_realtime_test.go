package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestScaffoldedRealtimeProjectsPassTheirOwnTests(t *testing.T) {
	bin, framework := scaffoldToolchain(t)
	clearScaffoldEnv(t)
	totals := map[string]string{"none": "tests: total=5 failed=0", "session": "tests: total=9 failed=0", "token": "tests: total=6 failed=0"}
	for _, auth := range []string{"none", "session", "token"} {
		t.Run(auth, func(t *testing.T) {
			project := scaffoldLocalProject(t, framework, "realtime", "sqlite", "--auth", auth)
			checkScaffoldSources(t, bin, project)

			for _, runtime := range []string{"vm", "evaluator"} {
				cmd := exec.Command(bin, "test", "--runtime="+runtime, "tests/")
				cmd.Dir = project
				out, err := cmd.CombinedOutput()
				if err != nil || !strings.Contains(string(out), totals[auth]) {
					t.Fatalf("%s tests: %v\n%s", runtime, err, out)
				}
			}
		})
	}
}

func TestRunNew_RealtimeTokenVerifiesJWTsAndHasNoPage(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--type", "realtime", "--auth", "token", "--with", "redis", "--yes"})

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	services := readFile(t, "proj/config/services.yaml")
	for _, want := range []string{
		"auth:\n  user: Member\n  jwt:\n    key: \"%jwt.secret%\"\n    alg: HS256\n    issuer: proj\n    resolver: MemberClaims\n",
		"  jwt.secret: \"%env(JWT_SECRET)%\"\n",
		"broadcast:\n  backplane: redis",
	} {
		if !strings.Contains(services, want) {
			t.Errorf("services.yaml lacks %q:\n%s", want, services)
		}
	}
	if overlay := readFile(t, "proj/config/services_test.yaml"); !strings.Contains(overlay, "broadcast:\n  backplane: local\n") {
		t.Errorf("the test overlay keeps the Redis backplane:\n%s", overlay)
	}
	if !strings.Contains(readFile(t, "proj/.env.test"), "JWT_SECRET=") {
		t.Error(".env.test has no JWT_SECRET")
	}
	for _, absent := range []string{"proj/templates/room.html", "proj/assets/room.ts", "proj/src/web/signup_controller.gb"} {
		if _, err := os.Stat(absent); err == nil {
			t.Errorf("%s should not be generated with token auth", absent)
		}
	}
	if strings.Contains(readFile(t, "proj/geblang.yaml"), "room.ts") {
		t.Error("the manifest builds room.ts without a page")
	}
}

func TestRunNew_RealtimeSessionUsesAccountsAndBuildsTheRoomClient(t *testing.T) {
	chdir(t, t.TempDir())

	code := runNew([]string{"proj", "--type", "realtime", "--auth", "session", "--yes"})

	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(readFile(t, "proj/geblang.yaml"), "    - room.ts\n") {
		t.Error("the manifest does not build room.ts")
	}
	room := readFile(t, "proj/src/web/room_controller.gb")
	if strings.Count(room, "    @Auth\n") != 4 {
		t.Errorf("every room route should need a signed-in user:\n%s", room)
	}
	if _, err := os.Stat("proj/src/web/signup_controller.gb"); err != nil {
		t.Errorf("session auth should generate the accounts pages: %v", err)
	}
}
