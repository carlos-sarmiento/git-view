#!/usr/bin/env bash
set -euo pipefail

if [[ -z "${CONFIG:-}" ]]; then
  echo "CONFIG must name a strict GitViewer YAML configuration" >&2
  exit 2
fi

GO="${GO:-go}"
BUN="${BUN:-bun}"

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"

# Build and exec the server directly instead of `go run`. `go run` starts the
# compiled binary as a child and does not reliably forward signals to it, so
# killing the wrapper on exit would orphan the server and leave the listener
# port bound. Signalling the built binary's own PID terminates it cleanly.
backend_binary="$(mktemp "${TMPDIR:-/tmp}/gitviewer-dev.XXXXXX")"

cleanup() {
  if [[ -n "${backend_pid:-}" ]]; then
    kill "${backend_pid}" 2>/dev/null || true
    wait "${backend_pid}" 2>/dev/null || true
  fi
  rm -f -- "${backend_binary}"
}
trap cleanup EXIT INT TERM

"${GO}" build -o "${backend_binary}" "${project_dir}/cmd/gitviewer"
"${backend_binary}" --config "${CONFIG}" &
backend_pid=$!

cd "${project_dir}/web"
"${BUN}" run dev
