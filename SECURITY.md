# Security Policy

Stack Atlas is early-stage software; this policy will evolve as the
project matures.

## Supported versions

There are no versioned releases yet. Only the `latest` rolling build
from the `main` branch is supported — a reported vulnerability will be
fixed against `main`, not backported to any earlier build.

## Reporting a vulnerability

Please do not open a public GitHub issue for a security vulnerability.

Instead, use GitHub's private vulnerability reporting: open this
repository's **Security** tab and select **Report a vulnerability**.
This creates a private advisory visible only to maintainers until a fix
is ready.

If private reporting isn't available on this repository, open a regular
issue asking for a secure contact channel — without describing the
vulnerability itself — and a maintainer will follow up.

We ask for reasonable time to investigate and address a report before
any public disclosure.

## Scope

Stack Atlas is designed to:

- Issue only read-only (`GET`) requests to the Git provider APIs it
  integrates with, and never require administrative provider
  permissions.
- Never log, print, or write access tokens to its output or error
  messages.
- Never follow HTTP redirects on API requests, so credentials can't be
  forwarded to an unintended host.
- Never escalate privileges (e.g. via `sudo`) in `install.sh`.

Reports about credential handling, `install.sh`, or the CI/CD release
pipeline (`.github/workflows/`) are all in scope, in addition to the
Go code itself.
