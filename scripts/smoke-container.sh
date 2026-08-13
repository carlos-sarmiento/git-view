#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"
image="${1:?container image is required}"
expected_version="${2:-$(tr -d '[:space:]' < "${project_dir}/VERSION")}"

test "$(docker run --rm "${image}" --version)" = "${expected_version}"

default_user="$(docker image inspect --format '{{.Config.User}}' "${image}")"
if [[ ! "${default_user}" =~ ^[1-9][0-9]*:[1-9][0-9]*$ ]]; then
  echo "Container default user must be a numeric non-root uid:gid: ${default_user}" >&2
  exit 1
fi

default_uid="${default_user%%:*}"
default_gid="${default_user##*:}"
random_odd() {
  local value
  value="$((20001 + (RANDOM * 2) % 30000))"
  if ((value % 2 == 0)); then
    value="$((value + 1))"
  fi
  printf '%s' "${value}"
}

runtime_uid="$(random_odd)"
runtime_gid="$(random_odd)"
while [[ "${runtime_uid}" == "${default_uid}" ]]; do runtime_uid="$(random_odd)"; done
while [[ "${runtime_gid}" == "${default_gid}" || "${runtime_gid}" == "${runtime_uid}" ]]; do
  runtime_gid="$(random_odd)"
done

container_name="gitviewer-smoke-${RANDOM}-$$"
cleanup() {
  docker stop "${container_name}" >/dev/null 2>&1 || true
}
trap cleanup EXIT

docker run --rm -d \
  --name "${container_name}" \
  --user "${runtime_uid}:${runtime_gid}" \
  --tmpfs /data:mode=1777 \
  --tmpfs /repos:mode=1777 \
  --tmpfs /runtime-home:mode=1777 \
  "${image}" --config /usr/share/gitviewer/config.example.yaml >/dev/null

for _ in $(seq 1 45); do
  health_status="$(docker inspect --format '{{.State.Health.Status}}' "${container_name}")"
  if [[ "${health_status}" == healthy ]]; then
    break
  fi
  if [[ "$(docker inspect --format '{{.State.Running}}' "${container_name}")" != true ]]; then
    break
  fi
  sleep 1
done

if [[ "$(docker inspect --format '{{.State.Health.Status}}' "${container_name}")" != healthy ]]; then
  docker logs "${container_name}" >&2
  echo "GitViewer container did not become healthy" >&2
  exit 1
fi

identity="$(docker exec "${container_name}" busybox sh -c 'printf "%s:%s" "$(id -u)" "$(id -g)"')"
if [[ "${identity}" != "${runtime_uid}:${runtime_gid}" ]]; then
  echo "Container identity ${identity} does not match ${runtime_uid}:${runtime_gid}" >&2
  exit 1
fi

health="$(docker exec "${container_name}" \
  busybox wget -qO- http://127.0.0.1:8080/api/v1/health 2>/dev/null)"
grep -Fq '"status":"healthy"' <<<"${health}"

docker exec "${container_name}" busybox sh -ceu '
  test -s /data/gitviewer.db
  test -w /runtime-home
  printf "runtime-home-write\n" > /runtime-home/smoke-write
  printf "repository-write\n" > /repos/smoke-write
  test -s /runtime-home/smoke-write
  test -s /repos/smoke-write
'

logs="$(docker logs "${container_name}" 2>&1)"
if grep -Eqi 'permission denied|operation not permitted|unable to open database|read-only file system' <<<"${logs}"; then
  printf '%s\n' "${logs}" >&2
  echo "Container logs contain a permission failure" >&2
  exit 1
fi

printf 'Validated %s as %s (default %s)\n%s\n' \
  "${image}" "${identity}" "${default_user}" "${health}"
