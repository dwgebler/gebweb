# Forms

<!-- doctest:strict -->

A web form has to be drawn, checked, and shown again with its mistakes marked.
Describe the form once, as a class with `@Assert` rules, and Gebweb does all
three: the class says what the fields are, `gebweb.Form<T>` carries what was
sent and what is wrong with it, and one template call draws it.

| You want to | See |
|---|---|
| Build a page with a form | [A contact form](#a-contact-form) |
| Start from generated files | [`gebweb generate form`](15b-generators.md#kinds) |
| Know what a handler can ask the form | [The form object](#the-form-object) |
| Add an error your own code finds | [Errors from your own code](#errors-from-your-own-code) |
| Show an existing record for editing | [Edit pages](#edit-pages) |
| Take lists, nested groups or rows | [Names and shapes](#names-and-shapes) |
| Offer a fixed set of values | [Choices](#choices) |
| Take an uploaded file | [Files](#files) |
| Change labels, layout or markup | [Drawing forms](25a-drawing-forms.md) |
| Split a form over several pages | [Multi-step forms](25b-multi-step-forms.md) |
| Write the HTML by hand and be redirected on errors | [Form redirects](25c-form-redirects.md) |

## A contact form

The page is a template that asks for the form to be drawn. Put it in
`templates/contact.html`:

<!-- doctest:file templates/contact.html -->
```html
<h1>Contact us</h1>
{{ renderForm(form, "Send") }}
```

Turn on views in `config/services.yaml`:

<!-- doctest:file config/services.yaml -->
```yaml
views:
  dir: templates
```

The input class lists the fields. The controller shows the empty form, and on a
post either shows it again or acts on it. Put this in `src/contact_app.gb`:

<!-- doctest:file contact_app.gb -->
```gb
import gebweb;
import io;

export class ContactInput {
    @Assert.notBlank
    string name;
    @Field(help: "We only use this to reply")
    @Assert.email
    string email;
    @Field("Your message", widget: "textarea")
    @Assert.notBlank
    string message;
}

@Controller("/contact")
class ContactController extends gebweb.Controller {
    @Get("")
    func show(gebweb.Request request, gebweb.Form<ContactInput> form): any {
        return this.view(request, "contact.html", {"form": form});
    }

    @Post("")
    func send(gebweb.Request request, gebweb.Form<ContactInput> form): any {
        if (!form.isValid()) {
            return this.view(request, "contact.html", {"form": form});
        }
        ContactInput input = form.data();
        io.println("From ${input.name}: ${input.message}");
        return this.redirect("/contact/thanks", 303);
    }
}

export func build(): gebweb.GebwebApp {
    return gebweb.app();
}
```

An invalid post shows the page again, with the status 422. What the visitor typed
is still there, and each message is beside its field. In a test,
[`client.submitForm`](14-testing.md#posting-forms) posts what a browser would:

<!-- doctest:run -->
```gb
import contact_app;
import gebweb;
import io;

let client = gebweb.TestClient(contact_app.build());

let failed = client.submitForm("/contact", {"name": "Mara", "email": "nope", "message": "Hello"});
io.println(failed.status);
io.println(failed.text().contains('value="Mara"'));
io.println(failed.text().contains("must be a valid email"));

let sent = client.submitForm("/contact", {
    "name": "Mara",
    "email": "mara@example.test",
    "message": "Hello",
});
io.println("${sent.status} ${sent.headers["Location"]}");
```

```text
422
true
true
From Mara: Hello
303 /contact/thanks
```

`this.view` and `gebweb.htmlView` choose the 422 when the page's context holds a
submitted form with errors. Give a `status` to send another one:
`this.view(request, "contact.html", {"form": form}, 200)`. A request from
[htmx](04a-views.md#htmx) gets a 200, because htmx does not show a 4xx response.

No session is needed. With [CSRF protection](23-csrf.md) on, the drawn form
includes the token.

## The form object

A handler takes at most one `gebweb.Form<T>`, where `T` is an input class.

| Member | Result |
|--------|--------|
| `form.isSubmitted()` | True for a POST, PUT or PATCH; false when the page is first shown. |
| `form.isValid()` | True when it was submitted and nothing is wrong with it. |
| `form.data()` | The input as a `T`. It throws unless the form is valid. |
| `form.errors()` | `dict<string, list<string>>` of messages by field name; `""` holds those of the form as a whole. |
| `form.addError(field, message)` | Adds a message. The form is then not valid. |
| `form.fill(source)` | Shows the values of a `T` until the form is submitted. |

The handler runs with an invalid form only for a browser, which is a request
whose `Accept` header prefers `text/html`. Other clients get the same responses
as from a handler that takes the input class directly: a 422 for a failed rule
and a 400 for a value of the wrong type. A JSON body is accepted from them too.

A checkbox that is not ticked and a multiple choice with nothing chosen send
nothing. In a `gebweb.Form<T>` a missing `bool` field is therefore `false` and a
missing list is empty. Use `?bool` when you need to tell the two apart. The same
goes for a nested class with only `bool` and list fields, even when it has a
default. A nullable one becomes null.

A blank nullable field is null, also when it has a default. Any other blank field
with a default gets the default, except a string, which stays blank.

## Errors from your own code

Some mistakes only your code can find, such as an address that is already
registered. Add the error and show the page again:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class SignupInput {
    @Assert.email
    string email;
}

@Controller("/signup")
class SignupController extends gebweb.Controller {
    @Post("")
    func create(gebweb.Form<SignupInput> form): any {
        if (form.isValid() && form.data().email == "taken@example.test") {
            form.addError("email", "This address is already registered");
        }
        if (!form.isValid()) {
            return form.errors();
        }
        return "created";
    }
}

let client = gebweb.TestClient(gebweb.app([SignupController()]));
let response = client.submitForm("/signup", {"email": "taken@example.test"});
io.println(response.text());
```

```text
{"email":["This address is already registered"]}
```

Use `""` as the field for a message about the whole form. It is drawn above the
fields.

## Edit pages

Give `fill` an input object with the record's current values. They are shown
until the visitor submits the form; then what the visitor sent is shown:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class ProfileInput {
    @Assert.notBlank
    string name;
    ?string website = null;
}

@Controller("/profile")
class ProfileController extends gebweb.Controller {
    @Get("")
    func edit(gebweb.Request request, gebweb.Form<ProfileInput> form): any {
        ProfileInput current = ProfileInput();
        current.name = "Mara";
        current.website = "https://example.test";
        return this.view(request, "contact.html", {"form": form.fill(current)});
    }
}

let page = gebweb.TestClient(gebweb.app([ProfileController()])).get("/profile").text();
io.println(page.contains('value="Mara"'));
io.println(page.contains('value="https://example.test"'));
```

```text
true
true
```

A password field and any other secret field is never filled in again. A field is
secret by its own name or its input name, or by the `password` widget; the
[names](25c-form-redirects.md) are the same as for a redirect.

## Names and shapes

Drawn forms use these names. Use them too when you write the inputs by hand:

| Field | Input names |
|-------|-------------|
| `string email;` | `email` |
| `list<string> tags;` | `tags`, repeated |
| `Address address;` | `address.city`, `address.postcode` |
| `list<Line> lines;` | `lines[0].sku`, `lines[1].sku` |

A nested class, or the class of a row, is checked by its own rules when the
field has `@Valid`. Errors use the same names, so the second row's problem is
under `lines[1].sku`. Rows may be numbered with gaps, as they are after one is
removed from the page: they are renumbered from 0 in the order sent.

<!-- doctest:run -->
```gb
import gebweb;
import io;

class Line {
    @Assert.notBlank
    string sku;
    @Assert.positive
    int quantity;
}

class OrderInput {
    @Assert.notBlank
    string customer;
    list<string> tags = [];
    @Valid
    @Assert.count(1)
    list<Line> lines = [];
}

@Controller("/orders")
class OrderController extends gebweb.Controller {
    @Post("")
    func create(gebweb.Form<OrderInput> form): any {
        if (!form.isValid()) {
            return form.errors();
        }
        let order = form.data();
        return {"tags": order.tags, "second": order.lines[1].sku};
    }
}

let client = gebweb.TestClient(gebweb.app([OrderController()]));
let browser = {"Accept": "text/html", "Content-Type": "application/x-www-form-urlencoded"};

func post(string fields): void {
    io.println(client.request("POST", "/orders", fields, browser).text());
}

post(
    "customer=Mara&tags=new&tags=urgent&lines[0].sku=A1&lines[0].quantity=2&lines[3].sku=B7&lines[3].quantity=1"
);
post("customer=Mara&lines[0].sku=A1&lines[0].quantity=2&lines[1].sku=&lines[1].quantity=many");
```

```text
{"tags":["new","urgent"],"second":"B7"}
{"lines[1].quantity":["must be a whole number"],"lines[1].sku":["must not be blank"]}
```

Names such as `tags[]` and `address[city]` are not read as lists or groups.
These shapes work on a plain input class parameter as well as in a
`gebweb.Form<T>`.

## Choices

`@Field(choices: ...)` limits a field to a set of values. It is drawn as a
select, and a post with any other value is refused. Each choice is a value, or a
list of a value and its label. A list field takes several choices.

When the choices come from a database, name a class instead. It is created by
the container, so its constructor can take a repository, and its `choices()`
returns the list:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class CategoryChoices {
    func choices(): list<any> {
        return [["news", "News"], ["howto", "How-to guides"]];
    }
}

class PostInput {
    @Field(choices: CategoryChoices)
    string category;
    @Field("Visible to", choices: ["everyone", "members"], widget: "radios")
    string audience;
}

@Controller("/posts")
class PostController extends gebweb.Controller {
    @Post("")
    func create(gebweb.Form<PostInput> form): any {
        return form.isValid() ? form.data().category : form.errors();
    }
}

let client = gebweb.TestClient(gebweb.app([PostController()]));
let browser = {"Accept": "text/html", "Content-Type": "application/x-www-form-urlencoded"};
io.println(client.request("POST", "/posts", "category=news&audience=members", browser).text());
io.println(client.request("POST", "/posts", "category=other&audience=members", browser).text());
```

```text
"news"
{"category":["is not one of the choices"]}
```

An enum field needs no `choices`: its values are the enum's.

## Files

A `gebweb.UploadedFile` field takes a file, and `list<gebweb.UploadedFile>`
takes several. Two rules check it:

| Rule | Passes when |
|------|-------------|
| `@Assert.fileSize("5 MB")` | The file is no larger. Give a number of bytes, or a number with `KB`, `MB` or `GB`. |
| `@Assert.fileType("image/png", "image/jpeg")` | The content is one of the types. `"image/*"` takes any image. |

The type is found from the content, not from the name or from what the browser
says. `file.detectedType()` returns it. Text of any kind is `text/plain`.

<!-- doctest:run -->
```gb
import bytes;
import gebweb;
import io;

class AvatarInput {
    @Assert.fileSize("1 MB")
    @Assert.fileType("image/png", "image/jpeg")
    gebweb.UploadedFile picture;
}

@Controller("/avatar")
class AvatarController extends gebweb.Controller {
    @Post("")
    func save(gebweb.Form<AvatarInput> form): any {
        return form.isValid() ? form.data().picture.detectedType() : form.errors();
    }
}

let client = gebweb.TestClient(gebweb.app([AvatarController()]));

func upload(bytes content): string {
    return client.multipart("/avatar", {"picture": {"filename": "me.png", "contentType": "image/png", "content": content}}, {"Accept": "text/html"}).text();
}

io.println(upload(bytes.fromHex("89504e470d0a1a0a0000000d49484452")));
io.println(upload(bytes.fromString("not a picture")));
```

```text
"image/png"
{"picture":["must be a file of type image/png, image/jpeg"]}
```

A drawn form with a file field sends multipart data without further settings.
A browser does not keep a chosen file, so the visitor has to choose it again
after a mistake. See [File uploads](12-file-uploads.md) for storing files safely.

## Reference

| Surface | Purpose |
|---------|---------|
| `gebweb.Form<T>` | The submitted form as a handler parameter. |
| `@Field(label?, help:, widget:, placeholder:, choices:, attrs:)` | How a field is drawn and which values it takes. See [Drawing forms](25a-drawing-forms.md#field-options). |
| `gebweb.Choice(value, label)` | One choice, as an alternative to a list of two strings. |
| `gebweb.UploadedFile` | A file field. |
| `gebweb.Wizard<T>` | A form over several pages. See [Multi-step forms](25b-multi-step-forms.md). |

Related chapters: [Validation](05-validation.md),
[Parameter binding](03-parameter-binding.md), [Views and templates](04a-views.md),
[CSRF](23-csrf.md) and [File uploads](12-file-uploads.md).
