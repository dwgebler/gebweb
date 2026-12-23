package main

import (
	"strings"
	"testing"
)

func TestStageTemplates_Minified_KeepsDocumentAndEndTags(t *testing.T) {
	src := `<!doctype html>
<html lang="en">
<head><title>{{ page.title }}</title></head>
<body>
  <ul><li>One</li><li>Two</li></ul>
  <p>Text</p>
  {% block content %}{% endblock %}
</body>
</html>`

	out := stageOneTemplate(t, "layout.html", src)

	for _, want := range []string{"<html", "<head>", "</head>", "<body>", "</body>", "</html>", "</li>", "</p>"} {
		if !strings.Contains(out, want) {
			t.Errorf("minified template lost %q: %q", want, out)
		}
	}
	if strings.Contains(out, "\n  <ul>") {
		t.Errorf("template was not minified: %q", out)
	}
}
