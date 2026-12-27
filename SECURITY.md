# Security policy

## Supported versions

Security fixes are made for the latest release only. Older versions do not get
their own fixes. Rebuild executables and container images after a security
release, because each one contains the runtime it was built with.

## Reporting a vulnerability

Report it privately on GitHub: open the repository's **Security** tab and choose
**Report a vulnerability**. Please do not open a public issue.

Include the output of `geblang --version`, a short program or request that shows
the problem, and what an attacker could do with it.

You will get a reply when the report has been read, and again when there is a
fix or a decision. Fixes are published in a new release and described in its
notes. Reporters are credited if they want to be.

## What counts

These are examples of problems to report:

- a crafted document, request or archive that crashes the runtime, uses
  unbounded memory or CPU, or gets past a documented limit
- a way past a protection the manual describes, such as path checks, TLS, JWT
  verification or package integrity
- privileged operations that run without their `--allow-*` option

Geblang is not a sandbox. A program can use the files, network and processes
that its operating-system user can, so what a program chooses to do is not a
vulnerability in Geblang.
