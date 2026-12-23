package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var viewDelimiterRefs = []string{
	"&#123;", "&#0123;", "&#x7b;", "&#X7B;", "&#x007B;", "&#123", "&lbrace;", "&lcub;",
	"&#125;", "&#0125;", "&#x7d;", "&#X7D;", "&#x007d;", "&rbrace;", "&rcub;",
	"&#37;", "&#x25;", "&percnt;", "&#35;", "&#X23;", "&num;",
}

func stageOneTemplate(t *testing.T, name, content string) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, filepath.Join("templates", name), content)
	staged := filepath.Join(root, "staged")
	if err := stageTemplates(filepath.Join(root, "templates"), staged, true); err != nil {
		t.Fatalf("stageTemplates: %v", err)
	}
	out, err := os.ReadFile(filepath.Join(staged, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestStageTemplates_EscapedViewDelimiters_SurviveMinificationUnchanged(t *testing.T) {
	var src strings.Builder
	src.WriteString("<h1>   {{ title }}   </h1>\n{% if show %}<p>shown</p>{% endif %}{# note #}\n")
	for _, ref := range viewDelimiterRefs {
		for _, open := range []string{"{", "%", "#"} {
			src.WriteString("<p>  text " + ref + ref + open + " </p>\n")
		}
		src.WriteString("<a title=\"" + ref + ref + ".name" + ref + "\" data-x='" + ref + "'>link</a>\n")
		src.WriteString("<pre><code>  " + ref + ref + ".name  </code></pre>\n")
		src.WriteString("<script>var s = \"" + ref + "\";</script><style>a::after{content:\"" + ref + "\"}</style>\n")
		src.WriteString("<textarea> " + ref + ref + " </textarea>\n")
	}

	out := stageOneTemplate(t, "page.html", src.String())

	if strings.Contains(out, "   {{ title }}   ") {
		t.Errorf("template was not minified: %q", out)
	}
	for _, tag := range []string{"{{ title }}", "{% if show %}", "{% endif %}", "{# note #}"} {
		if !strings.Contains(out, tag) {
			t.Errorf("real template tag %q lost: %q", tag, out)
		}
	}
	for _, opener := range []string{"{{", "{%", "{#"} {
		if got, want := strings.Count(out, opener), strings.Count(src.String(), opener); got != want {
			t.Errorf("%q occurs %d times after minification, %d in source: %q", opener, got, want, out)
		}
	}
	for _, ref := range viewDelimiterRefs {
		for _, want := range []string{
			"text " + ref + ref,
			ref + ref + ".name" + ref,
			"<code>  " + ref + ref + ".name  </code>",
			"var s = \"" + ref + "\"",
			"content:\"" + ref + "\"",
			"<textarea> " + ref + ref + " </textarea>",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("reference %q not kept in %q: %q", ref, want, out)
			}
		}
	}
	if strings.Contains(out, "gebwebref") {
		t.Errorf("placeholder leaked into output: %q", out)
	}
}

func TestStageTemplates_EscapedBracesInsideProse_StayEscaped(t *testing.T) {
	src := `<div class="prose measure"><p>Values in <code>&#123;&#123;...&#125;&#125;</code> are HTML-escaped automatically.</p></div>
<pre class="code-card"><code>&lt;h1&gt;Hello, &#123;&#123;.name&#125;&#125;&lt;/h1&gt;
    &#123;&#123;range .notes&#125;&#125;
    &lt;li&gt;&lt;a href="/note/&#123;&#123;.id&#125;&#125;"&gt;&#123;&#123;.title&#125;&#125;&lt;/a&gt;&lt;/li&gt;
    &#123;&#123;end&#125;&#125;</code></pre>
<p>{{ page.title }}</p>`

	out := stageOneTemplate(t, "compare.html", src)

	if strings.Count(out, "{{") != 1 || !strings.Contains(out, "{{ page.title }}") {
		t.Errorf("only the real tag may contain {{: %q", out)
	}
	for _, want := range []string{"<code>&#123;&#123;...&#125;&#125;</code>", "Hello, &#123;&#123;.name&#125;&#125;", "/note/&#123;&#123;.id&#125;&#125;"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %q", want, out)
		}
	}
}

func TestStageTemplates_EscapedBracesInsideHtmlComment_DroppedWithComment(t *testing.T) {
	src := "<!-- shows &#123;&#123;.name&#125;&#125; --><p>&#123;&#123;x&#125;&#125;</p><!-- unterminated &#123;"

	out := stageOneTemplate(t, "commented.html", src)

	if out != "<p>&#123;&#123;x&#125;&#125;</p>" {
		t.Errorf("staged = %q", out)
	}
}

func TestStageTemplates_LookalikeReferences_LeftToMinifier(t *testing.T) {
	src := "<p>&#1234; &#x7b0; &amp;#123; &#60;</p>"

	out := stageOneTemplate(t, "lookalike.html", src)

	if strings.Contains(out, "{") || !strings.Contains(out, "&amp;#123;") {
		t.Errorf("staged = %q", out)
	}
}
