#!/usr/bin/env bash
set -euo pipefail

if [[ -z "${CONFIG:-}" ]]; then
  echo "CONFIG must name a strict GitViewer YAML configuration" >&2
  exit 2
fi

GO="${GO:-go}"
BUN="${BUN:-bun}"

cleanup() {
  if [[ -n "${backend_pid:-}" ]]; then
    kill "${backend_pid}" 2>/dev/null || true
    wait "${backend_pid}" 2>/dev/null || true
  fi
}
trap cleanup EXIT INT TERM

"${GO}" run ./cmd/gitviewer --config "${CONFIG}" &
backend_pid=$!

cd web
"${BUN}" run dev
