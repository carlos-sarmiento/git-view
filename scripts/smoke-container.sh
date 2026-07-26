#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"
image="${1:?container image is required}"
expected_version="${2:-$(tr -d '[:space:]' < "${project_dir}/VERSION")}"

test "$(docker run --rm "${image}" --version)" = "${expected_version}"

container_name="gitviewer-smoke-${RANDOM}-$$"
cleanup() {
  docker stop "${container_name}" >/dev/null 2>&1 || true
}
trap cleanup EXIT

docker run --rm -d \
  --name "${container_name}" \
  --tmpfs /data:uid=10001,gid=10001,mode=0755 \
  --tmpfs /repos:uid=10001,gid=10001,mode=0755 \
  "${image}" --config /usr/share/gitviewer/config.example.yaml >/dev/null

for _ in $(seq 1 30); do
  if health="$(docker exec "${container_name}" \
      busybox wget -qO- http://127.0.0.1:8080/api/v1/health 2>/dev/null)"; then
    if grep -Fq '"status":"healthy"' <<<"${health}"; then
      printf '%s\n' "${health}"
      exit 0
    fi
  fi
  if [[ "$(docker inspect --format '{{.State.Running}}' "${container_name}")" != true ]]; then
    break
  fi
  sleep 1
done

docker logs "${container_name}" >&2
echo "GitViewer container did not become healthy" >&2
exit 1
