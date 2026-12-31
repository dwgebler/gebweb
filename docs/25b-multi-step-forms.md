# Multi-step forms

<!-- doctest:strict -->

A long form is easier to finish when it is split over several pages. Give each
page its own input class, list them in one class, and take a
`gebweb.Wizard<Signup>` in the handler. Gebweb keeps the finished steps between
pages, sends visitors back to a step they have not finished, and hands you
everything at the end.

| You want to | See |
|---|---|
| Build a form over several pages | [A sign-up in three steps](#a-sign-up-in-three-steps) |
| Know what the wizard offers | [The wizard object](#the-wizard-object) |
| Know what is kept and what is checked | [Rules for steps](#rules-for-steps) |
| Keep the steps somewhere else, or for longer | [Where steps are kept](#where-steps-are-kept) |

## A sign-up in three steps

Turn on views and a session, which holds the finished steps:

<!-- doctest:file config/services.yaml -->
```yaml
views:
  dir: templates
session:
  driver: file
  directory: var/sessions
  ttl: 3600
```

One template serves every step:

<!-- doctest:file templates/signup.html -->
```html
<p>Step {{ progress.number }} of {{ progress.total }}</p>
{% if progress.previous %}<a href="{{ progress.previous }}">Back</a>{% endif %}
{{ renderForm(form, progress.isLast ? "Create account" : "Next") }}
```

The fields of `Signup` are the steps, in order. The route ends in `{step}`, which
is the name of the field. Put this in `src/signup_app.gb`:

<!-- doctest:file signup_app.gb -->
```gb
import gebweb;

class Person {
    @Assert.notBlank
    string name;
    @Assert.email
    string email;
}

class Plan {
    @Field("Choose a plan", choices: ["free", "pro"], widget: "radios")
    string plan;
}

class Secret {
    @Assert.minLength(10)
    string password;
}

class Signup {
    Person person;
    Plan plan;
    Secret secret;
}

@Controller("/signup")
class SignupController extends gebweb.Controller {
    @Get("")
    func start(): any {
        return this.redirect("/signup/person", 303);
    }

    @Get("/{step}")
    func show(gebweb.Request request, gebweb.Wizard<Signup> wizard): any {
        return this.view(request, "signup.html", {
            "form": wizard.form(),
            "progress": wizard.progress(),
        });
    }

    @Post("/{step}")
    func save(gebweb.Request request, gebweb.Wizard<Signup> wizard): any {
        if (!wizard.form().isValid()) {
            return this.show(request, wizard);
        }
        if (!wizard.isLast()) {
            return wizard.advance();
        }
        Signup signup = wizard.data();
        return wizard.finish("/welcome?plan=" + signup.plan.plan);
    }
}

export func build(): gebweb.GebwebApp {
    return gebweb.app();
}
```

A visitor goes from step to step, and cannot open one before finishing those in
front of it:

<!-- doctest:run -->
```gb
import gebweb;
import io;
import signup_app;

let client = gebweb.TestClient(signup_app.build(), {"cookieJar": true});

func post(string step, dict<string, any> fields): void {
    let response = client.submitForm("/signup/" + step, fields);
    io.println("${step}: ${response.status} ${response.headers["Location"] ?? ""}".trim());
}

post("plan", {"plan": "pro"});
post("person", {"name": "Mara", "email": "mara@example.test"});
post("plan", {"plan": "other"});
post("plan", {"plan": "pro"});
io.println(client.get("/signup/person").text().contains('value="Mara"'));
post("secret", {"password": "correct-horse"});
```

```text
plan: 303 /signup/person
person: 303 /signup/plan
plan: 422
plan: 303 /signup/secret
true
secret: 303 /welcome?plan=pro
```

## The wizard object

| Member | Result |
|--------|--------|
| `wizard.form()` | The `gebweb.Form` of this step; see [Forms](25-forms.md#the-form-object). It shows what was stored when a visitor comes back to a finished step. |
| `wizard.step()` | This step's name. |
| `wizard.isLast()` | True on the last step. |
| `wizard.input(step)` | The input object of an earlier step, or null; for a summary. |
| `wizard.progress()` | A dict for the template: `step`, `number`, `total`, `isLast`, `previous`, and `steps` with each step's `name`, `url`, `done` and `current`. |
| `wizard.url(step)` | The address of a step. |
| `wizard.advance()` | Stores this step and redirects to the next. It throws unless the step is valid. |
| `wizard.data()` | The whole input as a `Signup`. It throws unless this is the last step and it is valid. |
| `wizard.finish(location)` | Forgets the stored steps and redirects. |

## Rules for steps

- **Every step is an input class.** A field of any other type stops the app at
  startup, as does a route without `{step}`.
- **Steps cannot be skipped.** A request for a step whose earlier steps are not
  finished goes to the first unfinished one. A client that is not a browser gets
  a 409.
- **Earlier steps are checked again on every request.** If one is no longer
  valid, for example because a choice has been withdrawn, the visitor goes back
  to it.
- **Passwords, other secrets and files belong in the last step.** They are not
  stored, so the app refuses to start when an earlier step has one. A field is a
  secret when its own name or its input name contains `password`, `passwd`, `secret`, `token`, `csrf`,
  `cvv` or `cvc`, is `pin` or ends in `_pin`, or when its widget is `password`.
- **Only the step's own fields are stored**, not the CSRF token or other names in
  the post.
- **Steps are posted as forms.** A JSON body gets a 415.

Nothing is created until the last step, so do the work, such as writing to the
database, after `data()` and before `finish()`.

## Where steps are kept

Steps are kept in the visitor's [session](24a-session-stores.md) for an hour
after the latest one, up to 64 KB for each wizard. A larger one gets a 413.

Other parameters in the address belong to the wizard. With
`/shops/{shop}/signup/{step}` a visitor has separate steps for each shop. A
session keeps the 10 wizards used last.

Change the time, the size or the store with `gebweb.useWizards`:

<!-- doctest:run -->
```gb
import gebweb;
import io;

class TableStore implements gebweb.WizardStore {
    dict<string, dict<string, any>> rows = {};

    func owner(dict<string, any> request): string {
        return ((request["headers"] ?? {}) as dict<string, any>)["X-User"] as string;
    }

    func load(dict<string, any> request, string key): ?dict<string, any> {
        return this.rows[this.owner(request) + "/" + key] ?? null;
    }

    func save(dict<string, any> request, dict<string, any> response, string key, dict<string, any> state): dict<string, any> {
        this.rows[this.owner(request) + "/" + key] = state;
        return response;
    }

    func clear(dict<string, any> request, dict<string, any> response, string key): dict<string, any> {
        this.rows.remove(this.owner(request) + "/" + key);
        return response;
    }
}

let app = gebweb.app([]);
gebweb.useWizards(app, TableStore(), {"ttl": 86400, "maxBytes": 20000});
io.println("ready");
```

```text
ready
```

A store loads, saves and clears one dict of plain values for a visitor and a
`key`, which names the wizard's class. `save` and `clear` return the response, so
that a store can add a cookie. Find the visitor from something they cannot change,
such as the signed-in user, rather than from a header as this example does. Pass
`null` as the store to change only the options.

Two windows of the same browser share the steps, because they share the session.

## Reference

| Surface | Purpose |
|---------|---------|
| `gebweb.Wizard<T>` | The wizard as a handler parameter. |
| `gebweb.useWizards(app, store?, {"ttl": 3600, "maxBytes": 65536})` | Where, how long and how much. |
| `gebweb.WizardStore` | The interface of a store. |

Related chapters: [Forms](25-forms.md), [Drawing forms](25a-drawing-forms.md) and
[Session stores](24a-session-stores.md).
