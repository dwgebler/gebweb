# Contributing

## Reporting a bug

Open an issue with a small application that shows the problem, the request you
sent, what you expected, what happened, the Gebweb version and the output of
`geblang --version`.

Report security problems privately. See [SECURITY.md](SECURITY.md).

## Suggesting a change

Open an issue before you write code for a new feature or a change in behaviour,
so the design can be agreed first. Small fixes to code or documentation can go
straight to a pull request.

## Making a change

You need [Geblang](https://github.com/dwgebler/geblang) at the version named in
the README, and the Go version in `go.mod` for the `gebweb` command. Run these
from the root of the repository:

```sh
geblang test tests/                       # framework tests
geblang test --runtime=evaluator tests/   # the same tests on the other runtime
go test ./...                             # tests for the gebweb command
```

- Add a test for each change in behaviour, and do not weaken or delete a test to
  make it pass.
- Do not use mocks. Test through `TestClient` and in-memory SQLite.
- Update the manual in `docs/` when behaviour changes.
- Run `geblang fmt` on Geblang code and `gofmt` on Go code.
- A bug in the Geblang language belongs in its own repository. Report it there
  instead of working around it here.
- Write your own code. If you adapt something, name the source and its licence
  in the pull request.

Contributions are made under the project's MIT licence.
