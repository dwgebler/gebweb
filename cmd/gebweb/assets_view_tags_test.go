package main

import (
	"strings"
	"testing"
)

func TestStageTemplates_ViewTagsMinifierWouldChange_KeptAsWritten(t *testing.T) {
	cases := map[string]string{
		"options from a loop":        `<select>{% for g in games %}<option value="{{ g.id }}">{{ g.name }}</option>{% endfor %}</select>`,
		"options from two branches":  `<select>{% if a %}<option>A</option>{% else %}<option>B</option>{% endif %}</select>`,
		"options inside a group":     `<select><optgroup label="x">{% for g in games %}<option>{{ g }}</option>{% endfor %}</optgroup></select>`,
		"options partial":            `{% for g in games %}<option>{{ g }}</option>{% endfor %}`,
		"datalist":                   `<datalist id="d">{% for g in games %}<option value="{{ g }}">{{ g }}</option>{% endfor %}</datalist>`,
		"condition inside a tag":     `<input type="checkbox" {% if user.role == 'player' %}checked{% endif %}>`,
		"mixed case inside a tag":    `<option {% if userName == "A B" %}selected{% endif %}>x</option>`,
		"spaces in a string literal": `<p>{{ "a  b" }}</p>`,
		"tags around a comment":      `<!-- {% if a %} --><b>x</b><!-- {% endif %} -->`,
		"boolean attribute value":    `<input disabled="{{ off }}">`,
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			got := stageOneTemplate(t, "page.html", src)

			if got != src {
				t.Fatalf("staged template changed:\n got %s\nwant %s", got, src)
			}
		})
	}
}

func TestStageTemplates_ValueWithoutSpaces_KeepsItsQuotes(t *testing.T) {
	src := `<b class="{{name}}" title='{{note}}' data-x="{{a}}{{b}}">x</b>`

	got := stageOneTemplate(t, "page.html", src)

	if got != src {
		t.Fatalf("attribute quoting changed:\n got %s\nwant %s", got, src)
	}
}

func TestStageTemplates_UnaffectedViewTags_StillMinified(t *testing.T) {
	src := "<ul>\n    {% for x in items %}\n    <li class=\"row\">{{ x }}</li>\n    {% endfor %}\n</ul>\n"

	got := stageOneTemplate(t, "page.html", src)

	if len(got) >= len(src) || strings.Contains(got, "\n    ") {
		t.Fatalf("template was not minified: %q", got)
	}
	for _, tag := range []string{"{% for x in items %}", "{{ x }}", "{% endfor %}"} {
		if strings.Count(got, tag) != 1 {
			t.Fatalf("tag %s missing or repeated in %q", tag, got)
		}
	}
}
