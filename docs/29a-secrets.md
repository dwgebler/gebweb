# Secrets

<!-- doctest:strict -->
<!-- docsite:split-from 29-services-yaml.md -->

A secret is a value nobody else may read, such as a database password or an API
key. [Configuration](29-services-yaml.md) refers to one with a
`%secret(NAME)%` marker, and Gebweb finds its value in the environment or in an
encrypted file that is safe to commit. This page covers where the value comes
from and how to store it.

| You want to | See |
|---|---|
| Store a secret and use it | [Your first secret](#your-first-secret) |
| Know which source wins | [Where a secret comes from](#where-a-secret-comes-from) |
| Avoid the common mistakes | [Rules for secrets](#rules-for-secrets) |
| Understand the encrypted files and their keys | [The per-environment store](#the-per-environment-store) |
| Ship secrets with a binary | [Secrets in a built binary](#secrets-in-a-built-binary) |
| List, change or remove secrets | [`gebweb secrets` CLI](#gebweb-secrets-cli) |
| Read secrets from your own service | [Custom providers](#custom-providers) |
| Keep using one `config/secrets.enc` file | [The legacy vault](#the-legacy-vault) |

## Your first secret

Create a store for the `prod` environment and put a value in it:

```sh
gebweb secrets init --env prod
gebweb secrets set MAIL_TOKEN --stdin --env prod < mail-token.txt
```

Then name the secret in `config/services.yaml`:

```yaml
parameters:
  mail.token: "%secret(MAIL_TOKEN)%"
```

`gebweb.getParameter(app, "mail.token")` now returns the value. Commit the
`.enc` files under `config/secrets/`. Never commit the `.key` file that `init`
created; a server gets the key from the `GEBWEB_SECRETS_KEY` environment
variable instead.

## Where a secret comes from

A `%secret(NAME)%` marker resolves, in this order:

1. the environment variable `NAME`, or the file `NAME_FILE` names (as for
   `%env()%`);
2. `config/secrets/<env>/NAME.enc`, for the current environment only;
3. the legacy vault, `config/secrets.enc`, when it exists;
4. otherwise an error naming `NAME` and the places it looked, never a value.


`<env>` is the lower-cased `GEBWEB_ENV`, or `prod` when it is unset: the same
name the [`services_<env>.yaml` overlay](29-services-yaml.md#per-environment-overlays)
uses. There is no fallback across environments, so production never reads a
development secret.

This order is the default store, used when no provider is registered:

- A `secrets` section keeps it and points the last step at its own `file` and
  `keyFile`; see [The `secrets` section](#the-secrets-section).
- A provider registered with `useSecrets(app, provider)` replaces it.
- A section with `enabled: false` turns secrets off, and a marker then throws.

Merely loading a parameter containing `%secret(name)%` does not read the
secret. Each secret is decrypted on its first use and cached for the process
in a synchronized store, so concurrent first reads are safe.

`gebweb migrate` resolves `%secret()%` in database URLs through the same order,
using the default paths.

## Rules for secrets

- Never give a secret a `:-` default. `%env(CSRF_SECRET:-something)%` starts
  the app with a value anyone can read in your repository; without the default
  a missing secret fails instead. `gebweb doctor` warns about such defaults.
- Never write a secret literally in `config/`: `gebweb build` embeds the
  directory, and the value can be extracted from the binary.
- Keep every key file out of git, images and release bundles. Inject
  `GEBWEB_SECRETS_KEY` in production; see
  [Deployment](37-deployment.md#configuration-and-secrets-in-production).

## The per-environment store

Each environment has its own directory of secrets and its own key:

| File | Holds | In git |
|---|---|---|
| `config/secrets/<env>/NAME.enc` | One encrypted secret | Yes |
| `config/secrets/<env>.key` | The environment's 32-byte key, base64-encoded | Never |

- **The key.** The app reads it, base64-encoded, from `GEBWEB_SECRETS_KEY` when
  that is set, otherwise from the untracked file `config/secrets/<env>.key`.
- **Names.** A name uses letters, digits, `_`, `.` and `-`; a name with a path
  separator never reaches the file system.
- **File format.** Each file holds one line of base64: a 12-byte nonce followed
  by the AES-256-GCM ciphertext and tag. The secret's name is bound in as
  additional data, so a renamed or swapped file fails to decrypt instead of
  supplying another secret's value.

This round trip builds a store in a temporary directory with a fresh key, so
no real secret is involved. It shows the environment variable winning over
the file, and the missing secret failing without any value in the message:

<!-- doctest:code-config the store and key are created at run time -->
<!-- doctest:run -->
```gb
import bytes;
import gebweb;
import io;
import path;
import secrets;
import sys;

let root = io.tempDir("manual-secrets-");
try {
    let key = secrets.randomBytes(32);
    io.mkdir(path.join(root, "prod"), 0o755);
    io.writeText(path.join(root, "prod.key"), bytes.toBase64(key));
    io.writeText(
        path.join(root, "prod", "MAIL_TOKEN.enc"),
        gebweb.encryptSecretValue("MAIL_TOKEN", "example-only-value", key)
    );
    sys.setenv("GEBWEB_ENV", "prod");
    let app = gebweb.app([], {"docs": false, "env": false});
    gebweb.useSecrets(app, gebweb.environmentSecrets(root));
    gebweb.parameter(app, "mail.token", "%secret(MAIL_TOKEN)%");
    gebweb.parameter(app, "missing", "%secret(NOT_STORED)%");
    io.println(gebweb.getParameter(app, "mail.token") == "example-only-value");
    sys.setenv("MAIL_TOKEN", "from-the-environment");
    io.println(gebweb.getParameter(app, "mail.token"));
    try {
        gebweb.getParameter(app, "missing");
    } catch (RuntimeError e) {
        io.println(e.message.startsWith("gebweb secrets: secret 'NOT_STORED' not found"));
    }
} finally {
    io.remove(root);
}
```

```text
true
from-the-environment
true
```

`gebweb.environmentSecrets(root = "config/secrets")` returns this store as a
`SecretsProvider`; `gebweb.encryptSecretValue(name, value, key)` writes one
file body.

## Secrets in a built binary

Per-environment secret files, `config/secrets/<env>/NAME.enc`, are embedded with
the rest of `config/` and follow the same per-file rule as
[other configuration](29-services-yaml.md#embedded-configuration-in-a-built-binary).
A binary built with them resolves `%secret()%` from any directory once it has
the key.

Keys are never read from the embedded copy, and the legacy vault is not either.
These resolve against the working directory only:

- the `file` and `keyFile` of the `secrets` section;
- the `config/secrets.enc` and `config/secrets.key` defaults;
- `config/secrets/<env>.key`.

Supply them on the deploy host, or the key through `GEBWEB_SECRETS_KEY`.

- **`gebweb build`** leaves those files out of the binary and prints each one,
  and refuses to build when a `resources:` entry would include one.
- **`geblang build`** embeds whatever `resources:` lists, so with it list
  `config/*.yaml` rather than `config` when the directory holds a key.

## `gebweb secrets` CLI

Run these commands from the project root. With `--env`, or once
`config/secrets/` exists, they manage the per-environment store; otherwise the
[legacy vault](#the-legacy-vault). See
[`gebweb secrets`](15-cli.md#gebweb-secrets-initsetgetlistrmedit) for every
option.

```sh
gebweb secrets init                      # legacy vault
gebweb secrets set mail.token --stdin < mail-token.txt
gebweb secrets list
gebweb secrets get mail.token
gebweb secrets rm mail.token
gebweb secrets edit
gebweb secrets init --key-file private/vault.key --file config/vault.enc
```

| Command / option | Behavior |
|------------------|----------|
| `init` | Generate a key (and an empty vault); refuse overwrites unless `--force`; add the key to `.gitignore`, creating it when the project has none. |
| `set name value` | Add or replace a value and re-encrypt. `--stdin` reads the value from standard input. |
| `get name` | Print the plaintext value; avoid logs/history captures. |
| `list` | Print sorted secret names. |
| `rm name` | Delete a secret. |
| `edit` | Legacy vault: open JSON in `$VISUAL`, then `$EDITOR`; re-encrypt valid saved JSON. |
| `--env ENV` | Use the per-environment store for `ENV`. |
| `--key-file PATH` | Alternate legacy key file; a nonempty `GEBWEB_SECRETS_KEY` still takes precedence. |
| `--file PATH` | Alternate legacy vault file. |

- **Typed values.** A value given to `set` on the command line can enter shell
  history and process listings; use `--stdin` for real credentials.
- **File modes.** `init` creates key files with mode `0600`. `edit` uses a
  temporary plaintext file with mode `0600` in a private directory with mode
  `0700`, both removed when the command finishes, fails or is stopped with
  `SIGINT` or `SIGTERM`.
- **Keys.** Keep keys out of source control and deployment bundles. Store the
  encrypted files separately from their keys and arrange production key
  injection explicitly.

## Custom providers

To read secrets from somewhere else, such as a cloud secrets manager, implement
`SecretsProvider` and register it with `gebweb.useSecrets(app, provider)`. A
provider has two methods, `getSecret(string name): string` and
`hasSecret(string name): bool`. Throw when a requested secret is missing. Keep
provider access bounded and safe for shared use across requests.

## The legacy vault

The legacy vault is a single encrypted file, `config/secrets.enc` by default,
that holds every secret as one AES-256-GCM-encrypted JSON object. It is the last
place the default store looks. The vault is decrypted on first read and cached.

A provider can also be registered in code with `useSecrets`, which replaces the
`secrets` section; this round trip does so because it creates a temporary vault
and a fresh key at run time. No actual secret or key is printed:

<!-- doctest:code-config the vault and key are created at run time -->
<!-- doctest:run -->
```gb
import gebweb;
import gebweb.secretstore as secretstore;
import io;
import path;
import secrets;

let directory = io.tempDir("manual-vault-");
try {
    let key = secrets.randomBytes(32);
    string file = path.join(directory, "secrets.enc");
    io.writeText(file, gebweb.encryptSecrets({"mail.token": "example-only-value"}, key));
    let provider = secretstore.EncryptedFileSecretsProvider(file, key);
    let app = gebweb.app([], {"docs": false});
    gebweb.parameter(app, "mail.token", "%secret(mail.token)%");
    gebweb.useSecrets(app, provider);
    io.println(provider.hasSecret("mail.token"));
    io.println(gebweb.getParameter(app, "mail.token") == "example-only-value");
    io.println(provider.hasSecret("missing"));
} finally {
    io.remove(directory);
}
```

```text
true
true
false
```

The convenience `gebweb.encryptedFileSecrets(path = "config/secrets.enc")`
loads a base64 key from nonempty `GEBWEB_SECRETS_KEY`, otherwise from
`config/secrets.key`.

- The key must decode to 32 bytes.
- A custom vault path does not change the default key path.
- The factory reads the key immediately; the encrypted file is decrypted on
  first access.
- There is no automatic vault refresh; recreate the provider/application when
  rotating it.

The vault's wire format is base64-encoded `12-byte nonce || ciphertext`
(including the authentication tag), wrapped at 80 columns between
`-----BEGIN GEBWEB SECRETS-----` and `-----END GEBWEB SECRETS-----`.

### The `secrets` section

The section names the legacy vault that the default store falls back to:

```yaml
secrets:
  file: config/secrets.enc      # the default
  keyFile: config/secrets.key   # the default
csrf:
  secret: "%secret(csrf.key)%"
```

`%secret(name)%` markers in every other section and in `parameters` resolve
through it, whenever they are read, so no `useSecrets` call is needed. Without
the section the same store applies with the default paths. A `file` named here
must exist when a secret falls through to it. `gebweb.useSecrets(app, provider)`
replaces it.
