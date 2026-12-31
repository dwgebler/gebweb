# Drawing forms

<!-- doctest:strict -->

`renderForm` draws a whole form from its input class: labels, inputs, help,
messages and the CSRF token. This page shows how to change what it draws, from
one label to every piece of markup.

| You want to | See |
|---|---|
| Change a label, a hint or the kind of input | [Field options](#field-options) |
| Put fields in your own order or layout | [Drawing the parts yourself](#drawing-the-parts-yourself) |
| Let visitors add and remove rows | [Rows](#rows) |
| Change the HTML of every form | [Replacing the templates](#replacing-the-templates) |

The helpers are available in every template once views are on. They take the
`gebweb.Form` that the handler passed to the template; see [Forms](25-forms.md).

## What is drawn

<!-- doctest:file config/services.yaml -->
```yaml
views:
  dir: templates
```

<!-- doctest:file templates/page.html -->
```html
{{ renderForm(form, "Save") }}
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

class ProfileInput {
    @Field("Full name", help: "As on your passport")
    @Assert.length(2, 80)
    string name;
    bool newsletter;
}

@Controller("/profile")
class ProfileController extends gebweb.Controller {
    @Get("")
    func show(gebweb.Request request, gebweb.Form<ProfileInput> form): any {
        return this.view(request, "page.html", {"form": form});
    }
}

let html = gebweb.TestClient(gebweb.app([ProfileController()])).get("/profile").text();
for (line in html.split("\n")) {
    if (!line.trim().isEmpty()) {
        io.println(line);
    }
}
```

```text
<form method="post">
<div class="form-row"><label for="ProfileInput-name">Full name</label>
<input type="text" id="ProfileInput-name" name="name" required minlength="2" maxlength="80" aria-describedby="ProfileInput-name-help">
<p class="form-help" id="ProfileInput-name-help">As on your passport</p></div>
<div class="form-row form-check"><input type="checkbox" id="ProfileInput-newsletter" name="newsletter" value="1"> <label for="ProfileInput-newsletter">Newsletter</label>
</div>
<p class="form-actions"><button type="submit">Save</button></p>
</form>
```

Values, labels, help and messages are escaped. Help and messages are linked to
their input with `aria-describedby`, and an input with an error has
`aria-invalid`. The markup has no styles; use the class names `form-row`,
`form-check`, `form-help`, `form-errors`, `form-choice`, `form-rows`,
`form-repeat` and `form-actions` in your own CSS.

The rules on the input class also set the browser's own checks, such as
`required`, `maxlength`, `min` and `max`. A format rule such
as `@Assert.email`, a minimum length and a list of allowed values without `""`
make the field `required`; give the field a nullable type,
such as `?string`, if it can be left blank. The server always checks again.

Input ids are made from the class and field name. Two forms of the same class on
one page would have the same ids, so give them different input classes.

## Field options

`@Field` says how a field is drawn. Everything is optional:

| Option | Meaning |
|--------|---------|
| The first argument, or `label:` | The label. Without it the name is used: `firstName` becomes "First name". |
| `help:` | A line of help under the input. |
| `placeholder:` | The placeholder, or the text of a select's blank choice. |
| `widget:` | The kind of input; see below. |
| `choices:` | The values to choose from; see [Choices](25-forms.md#choices). |
| `attrs:` | A dict of further HTML attributes for the input, such as `{"rows": 6, "autocomplete": "off"}`. |

A misspelled option stops the app at startup.

The kind of input follows from the field's type and rules:

| Field | Drawn as |
|-------|----------|
| `string` | A text input; `email`, `url` or `password` where the rules or the name say so. |
| `int`, `decimal`, `float` | A number input. |
| `bool` | A checkbox. |
| An enum, or a field with `choices` | A select; for a list, one that takes several. |
| `gebweb.UploadedFile` | A file input. |
| A nested class | A fieldset with its fields. |
| A list of a class | Rows. |

`widget:` replaces that with `textarea`, `select`, `radios`, `checkboxes`,
`hidden` or an HTML input type such as `tel` or `color`.

Labels, help and choices go through [translation](30-i18n.md) when it is set up:
write a catalog key as the label.

## Drawing the parts yourself

To control order and layout, draw the form piece by piece:

<!-- doctest:file templates/address.html -->
```html
{{ formStart(form, "/address") }}
{{ formErrors(form) }}
<div class="columns">
    {{ formRow(form, "city") }}
    {{ formRow(form, "postcode") }}
</div>
<div class="odd-one">
    {{ formLabel(form, "country") }} {{ formInput(form, "country") }}
    {{ formErrors(form, "country") }}
</div>
<button>Save</button>
{{ formEnd(form) }}
```

| Helper | Draws |
|--------|-------|
| `renderForm(form, submit, action)` | The whole form. `submit` is the button's text and `action` where it posts; without one it posts to the page's own address. |
| `formStart(form, action)` | The opening tag, with the encoding a file field needs, and the CSRF token. |
| `formRow(form, name)` | A field's label, input, help and errors. |
| `formLabel(form, name)`, `formInput(form, name)` | One of those parts. |
| `formErrors(form, name)` | A field's messages. Without a name, those of the form as a whole. |
| `formField(form, name)` | Nothing: it returns the field's id, name, value, label, errors and attributes for markup of your own. |
| `formRows(form, name)` | Nothing: it returns the rows of a list, each usable in place of `form`. |
| `formEnd(form)` | The closing tag. |

`name` is the input name, so nested fields and rows are `address.city` and
`lines[0].sku`.

## Rows

A list of a class is drawn as one group of fields for each row, followed by a
blank row inside a `<template>` element, which browsers do not show or send.
A short script can copy it to add a row. Its names contain `__row__` where the
number goes. Put this in a file your pages load, such as `public/rows.js`:

```js
for (const rows of document.querySelectorAll(".form-rows")) {
    const blank = document.getElementById(rows.id.replace(/-rows$/, "-blank"));
    let next = rows.children.length;

    const addRemove = (row) => {
        const button = document.createElement("button");
        button.type = "button";
        button.textContent = "Remove";
        button.addEventListener("click", () => row.remove());
        row.append(button);
    };
    for (const row of rows.children) {
        addRemove(row);
    }

    const add = document.createElement("button");
    add.type = "button";
    add.textContent = "Add another";
    add.addEventListener("click", () => {
        rows.insertAdjacentHTML("beforeend", blank.innerHTML.replaceAll("__row__", next));
        next += 1;
        addRemove(rows.lastElementChild);
    });
    rows.after(add);
}
```

Removing a row leaves a gap in the numbers, which is accepted. Rows inside rows
have their own `__row__` and need a script of their own.

To lay the rows out yourself, for example as a table, loop over them:

<!-- doctest:file templates/order.html -->
```html
{{ formStart(form) }}
<table>
{% for line in formRows(form, "lines") %}
<tr><td>{{ formInput(line, "sku") }}{{ formErrors(line, "sku") }}</td></tr>
{% endfor %}
</table>
{{ formEnd(form) }}
```

## Replacing the templates

Each piece of markup is a template of its own. A file with the same name in your
templates directory is used instead, for every form in the app:

| File | Draws |
|------|-------|
| `form/form.html` | The whole form for `renderForm`. |
| `form/start.html`, `form/end.html` | The opening and closing tags. |
| `form/row.html` | A field with its label, help and errors. |
| `form/label.html`, `form/help.html`, `form/errors.html` | One part of a row. |
| `form/attributes.html` | An input's further attributes. |
| `form/widget/input.html` | Every single-line input. |
| `form/widget/textarea.html`, `checkbox.html`, `select.html`, `radios.html`, `checkboxes.html`, `file.html` | That kind of input. |
| `form/widget/group.html`, `rows.html`, `list.html` | A nested class, rows, and a list of plain values. |

This row puts the errors first and uses the app's own class name:

<!-- doctest:file templates/form/row.html -->
```html
<div class="field">{{ errors }}{{ label }}{{ input }}{{ help }}</div>
```

<!-- doctest:file templates/form/label.html -->
```html
<label class="field-label" for="{{ field.id }}">{{ field.label }}</label>
```

<!-- doctest:run -->
```gb
import gebweb;
import io;

class CityInput {
    string city;
}

@Controller("/city")
class CityController extends gebweb.Controller {
    @Get("")
    func show(gebweb.Request request, gebweb.Form<CityInput> form): any {
        return this.view(request, "page.html", {"form": form});
    }
}

let html = gebweb.TestClient(gebweb.app([CityController()])).get("/city").text();
io.println(
    html.contains('<div class="field"><label class="field-label" for="CityInput-city">City</label>')
);
```

```text
true
```

`errors`, `label`, `input` and `help` are already drawn when `row.html` gets
them. `field` has `id`, `name`, `label`, `help`, `type`, `widget`, `value`,
`choices`, `errors` and `attrs`. When you write a helper of your own that returns
markup, wrap the result in `gebweb.safeHtml(html)` so that it is not escaped
again; everything inside it must already be escaped.

## Reference

Related chapters: [Forms](25-forms.md), [Views and templates](04a-views.md),
[Internationalisation](30-i18n.md) and [Asset pipeline](26-assets.md).
