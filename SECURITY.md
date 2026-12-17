# Security policy

## Supported versions

Only the `main` branch is supported. Fixes land on `main` and in the next
dated release.

## Reporting a vulnerability

Report vulnerabilities privately through GitHub's private vulnerability
reporting on
[github.com/carlos-sarmiento/git-view](https://github.com/carlos-sarmiento/git-view/security/advisories/new).
Do not open a public issue for a security problem. Include the version or
commit, the configuration that matters, and the steps or requests that
reproduce it.

## Scope

GitViewer has no accounts or login. It relies on listening on loopback, or on
an authenticating reverse proxy in front of it, as described in the README.
Reports are most useful for:

- reaching a non-loopback listener without `behind_authenticating_proxy` set;
- cross-site requests that pass the Host, Origin and request-marker checks;
- reading or changing a path outside a configured repository root, including
  through symlinks;
- running a command, Git option or argument that the browser supplied;
- credentials from remote URLs or Git output leaking into responses, logs or
  operation records.

Out of scope: anything that needs an attacker to already pass the operator's
reverse proxy, and code that configured repositories run themselves (hooks,
filters, credential helpers), which the README describes as trusted.
