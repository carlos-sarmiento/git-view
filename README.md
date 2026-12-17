# GitViewer

GitViewer is a self-hosted browser control surface for Git repositories on a
remote machine. It discovers every repository beneath explicit filesystem
roots, shows the working state that needs attention, and exposes ordinary Git
workflows without becoming an IDE or remote shell.

The service uses the installed `git` executable and runs as the same Unix user
that owns the repositories. The production build is one Go binary with the
React application embedded inside it.

## Current P0 surface

- Configured-root discovery, including hidden paths, nested repositories, and
  linked worktrees.
- Repository dashboard, search, aliases, pins, groups, scan reports, and SSE
  invalidation.
- Independent staged, unstaged, untracked, renamed, deleted, submodule, and
  conflict state from porcelain v2.
- Read-only tree, file, staged diff, unstaged diff, and commit history views.
- Stage, unstage, tracked discard, confirmed untracked deletion, commit,
  commit-all-tracked, and amend.
- Fetch, pull, pull with rebase, push, publish, and two-phase sync.
- Local and remote branch listing, branch creation, and checkout.
- Merge, rebase, cherry-pick, and revert interruption detection with safe
  continue and confirmed abort.
- Persistent repository metadata and operation records, bounded Git output,
  common-Git-directory mutation serialization, origin/host checks, and path
  containment.

The implementation contract is in [api/openapi.yaml](api/openapi.yaml). The P0
acceptance gates are in
[docs/parity-acceptance.md](docs/parity-acceptance.md), and the visual direction
is in [docs/design-reference.md](docs/design-reference.md).

## Requirements

- Linux x86_64 (the release build and the container target it; other Unix
  systems may work from source but are not tested).
- Git 2.39 or newer.
- A writable state directory and one or more readable/writable repository
  roots.
- For access from another machine, a reverse proxy that authenticates every
  request (see [Reverse proxy](#reverse-proxy)).

Building from source needs Go (the version in `go.mod`, currently 1.26) and
Bun (the version in `.bun-version`). Container builds need only Docker.

GitViewer deliberately inherits the runtime user's `HOME`, Git configuration,
SSH agent, credential helpers, signing configuration, hooks, filters, and LFS
behavior. It never stores provider credentials.

## Quick start

Build the binary with the frontend embedded:

```bash
git clone https://github.com/carlos-sarmiento/git-view.git
cd git-view
(cd web && bun install --frozen-lockfile)
make build
```

Install it, create the default configuration, and start it as a user systemd
service:

```bash
install -Dm755 dist/gitviewer "$HOME/.local/bin/gitviewer"
"$HOME/.local/bin/gitviewer" setup
```

Open <http://127.0.0.1:8080>. The default configuration watches `~/projects`
and listens on loopback only.

`gitviewer setup` preserves an existing `~/.config/gitviewer/conf.yaml`. When
the file does not exist, it creates a working local-only configuration with
`~/projects` as the repository root and creates the required state directory.
It also installs `~/.config/systemd/user/gitviewer.service` and runs:

```bash
systemctl --user daemon-reload
systemctl --user enable --now gitviewer.service
```

Use `systemctl --user restart gitviewer` after configuration changes and
`systemctl --user stop gitviewer` to stop it. Without systemd, run the binary
directly:

```bash
gitviewer --config "$HOME/.config/gitviewer/conf.yaml"
```

## Container image

No prebuilt image is published. Build and smoke-test one locally:

```bash
make container-build
make container-smoke
```

The image contains Git, Git LFS, SSH client support, and the embedded frontend.
It runs as UID/GID `10001` by default and works under any other UID/GID passed
with `--user`. It requires a configuration mount. Copy the Docker example and
make each mounted repository readable, writable, and searchable by the
container's identity:

```bash
cp config.docker.example.yaml config.docker.yaml
docker run --rm --network host \
  --mount type=bind,src="$PWD/config.docker.yaml",dst=/config/conf.yaml,readonly \
  --mount type=bind,src="$HOME/projects",dst=/repos \
  --mount type=volume,src=gitviewer-data,dst=/data \
  gitviewer:dev
```

The example configuration binds to loopback, so the testing command uses Linux
host networking. Binding another interface also requires
`behind_authenticating_proxy: true`; see [Reverse proxy](#reverse-proxy).
The container stays fail-fast: it does not run `gitviewer setup`, create
configuration implicitly, or install a service.

## Configuration

Run `gitviewer setup` to create `~/.config/gitviewer/conf.yaml`, or copy
`config.example.yaml` there and replace every example value. Configuration is
strict: unknown or missing fields fail startup, and every repository root and
the database parent directory must already exist.

The trusted proxy host list must include the `Host` value the service receives.
Mutation requests also require an allowed `Origin` and
`X-GitViewer-Request: mutation`.

## Development

Install frontend dependencies once:

```bash
cd web
bun install --frozen-lockfile
```

Start the backend and Vite development server together:

```bash
make dev CONFIG="$HOME/.config/gitviewer/conf.yaml"
```

Vite listens on `127.0.0.1:5173` and proxies `/api` to the example backend
listener at `127.0.0.1:8080`.

Run the main validation gate:

```bash
make check
```

`VERSION` is the canonical release version, a dated `YYYY.MM.DD[.N]` string: the
first release of a day has no suffix and each later release that day increments
`.1`, `.2`, and so on (tags are `v<version>`). `make version-bump` computes the
next one from today's date and the published tags, writing it across `VERSION`,
`web/package.json`, and the OpenAPI document. `make check` verifies those three
stay in sync.

## Production build

```bash
make build
```

The build order matters: Vite writes `web/dist`, then Go embeds those assets in
`dist/gitviewer`. The build injects `VERSION` into `gitviewer --version`; no
frontend files are required beside the resulting binary.

## User service deployment

Install the binary, then let it create the default configuration and user unit:

```bash
install -Dm755 dist/gitviewer "$HOME/.local/bin/gitviewer"
gitviewer setup
```

Inspect startup and Git operation failures with:

```bash
journalctl --user -u gitviewer -f
```

If the service must start before interactive login, enabling lingering is a
deployment-host decision. The reusable unit intentionally does not name a user,
UID, GID, home directory, fixed repository root, or fixed writable path.

## Reverse proxy

GitViewer intentionally has no application accounts or login: anyone who can
reach its listener can read and change every configured repository. It
therefore listens on loopback only (`127.0.0.1`, `::1` or `localhost`) and
refuses to start with any other `listen_address`.

To reach it from another machine, put a reverse proxy that authenticates every
request in front of it and proxy an HTTPS origin to the listener. Keep the
listener on loopback when the proxy runs on the same host. When the proxy is
elsewhere (for example, a container port), set a non-loopback
`listen_address` together with:

```yaml
behind_authenticating_proxy: true
```

This setting is your statement that nothing reaches the listener without
passing through that proxy; GitViewer cannot check it. Preserve `Host` and
forward normal proxy headers. Do not add permissive CORS.

A minimal Caddy example is provided at
`packaging/reverse-proxy/Caddyfile.example`. Replace its placeholder basic-auth
block with the deployment host's established authentication policy.

## Trust boundary

Configured repositories are trusted code. Git hooks, filters, signing helpers,
credential helpers, and repository-local tooling may execute as the service
user during Git operations. Browser clients cannot provide a working directory,
shell command, raw Git flag list, or path outside a configured repository.

## License

GitViewer is licensed under the GNU Affero General Public License v3.0; see
[LICENSE](LICENSE). Report security problems as described in
[SECURITY.md](SECURITY.md).
