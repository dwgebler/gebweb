package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const pluginProbeMain = `module main;
import gebweb;

class PayPlugin extends gebweb.Plugin {
    func PayPlugin() {
        parent("pay");
    }

    func section(): ?dict<string, any> {
        return {"name": "gebweb_pay", "keys": {"key": "string"}};
    }
}

@Tag("pay.handler")
class Receipts {}

@Tag("event.subscriber")
class Listener {
    @On("order.placed")
    @Transactional
    func placed(gebweb.Event event): void {}
}

class Home {
    @Get("/")
    func index(): string {
        return "ok";
    }
}

export func main(list<string> args): int {
    let app = gebweb.app([Home()], {"docs": false});
    gebweb.plugin(app, PayPlugin());
    gebweb.cli(app);
    return 0;
}
`

func writePluginProbe(t *testing.T, services string) {
	t.Helper()
	bin, framework := scaffoldToolchain(t)
	chdir(t, t.TempDir())
	t.Setenv("GEBLANG_BIN", bin)
	files := map[string]string{
		"geblang.yaml":         "name: plugin-probe\nversion: 1.0.0\nsource: src\ndependencies:\n  gebweb:\n    path: " + framework + "\n",
		"config/services.yaml": services,
		"src/main.gb":          pluginProbeMain,
	}
	for name, body := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDoctor_AcceptsAPluginSectionAndWarnsAboutDecoratorsWithoutEffect(t *testing.T) {
	writePluginProbe(t, "events: {}\ngebweb_pay:\n  key: sample\n")
	var output bytes.Buffer

	code := doctorTo(&output, nil)

	if code != 0 || !strings.Contains(output.String(), `warning: @Tag("pay.handler") on `) || !strings.Contains(output.String(), "warning: @Transactional has no effect on the event handler ") || !strings.Contains(output.String(), "Home.index") {
		t.Fatalf("doctor exit %d:\n%s", code, output.String())
	}
}

func TestDoctor_ReportsASectionNoPluginClaims(t *testing.T) {
	writePluginProbe(t, "gebweb_pya:\n  key: sample\n")
	var output bytes.Buffer

	code := doctorTo(&output, nil)

	want := "gebweb config: unknown section 'gebweb_pya' in config/services.yaml; did you mean 'gebweb_pay'?"
	if code != 1 || !strings.Contains(output.String(), want) {
		t.Fatalf("doctor exit %d:\n%s", code, output.String())
	}
}
