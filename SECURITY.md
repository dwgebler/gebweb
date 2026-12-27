# Security policy

## Supported versions

Security fixes are made for the latest release only. Older versions do not get
their own fixes. Rebuild executables and container images after a security
release, because each one contains the runtime it was built with.

## Reporting a vulnerability

Report it privately on GitHub: open the repository's **Security** tab and choose
**Report a vulnerability**. Please do not open a public issue.

Include the Gebweb version, the output of `geblang --version`, a small
application or request that shows the problem, and what an attacker could do
with it.

You will get a reply when the report has been read, and again when there is a
fix or a decision. Fixes are published in a new release and described in its
notes. Reporters are credited if they want to be.

## What counts

These are examples of problems to report:

- a way past a protection the manual describes, such as authentication, access
  rules, CSRF tokens, sessions, the firewall, rate limits or upload checks
- a crafted request that crashes the application or uses unbounded memory or CPU
- output that reaches a page without escaping when the manual says it is escaped
- secrets or internal errors shown to a client in production

Report a problem in the Geblang language or standard library to the
[Geblang repository](https://github.com/dwgebler/geblang) in the same way.
