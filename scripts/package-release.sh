#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"
binary="${1:-${project_dir}/dist/gitviewer}"
output_dir="${2:-${project_dir}/dist}"

binary="$(realpath -- "${binary}")"
output_dir="$(realpath -m -- "${output_dir}")"
if [[ ! -x "${binary}" ]]; then
  echo "GitViewer binary is missing or not executable: ${binary}" >&2
  exit 1
fi
case "${output_dir}" in
  "${project_dir}" | "${project_dir}/"*) ;;
  *)
    echo "Package output must remain inside ${project_dir}" >&2
    exit 1
    ;;
esac

mkdir -p "${output_dir}"
staging="$(mktemp -d "${TMPDIR:-/tmp}/gitviewer-package.XXXXXX")"
trap 'rm -rf -- "${staging}"' EXIT

install -d "${staging}/bin" "${staging}/packaging/systemd" "${staging}/packaging/reverse-proxy"
install -m 0755 "${binary}" "${staging}/bin/gitviewer"
install -m 0644 "${project_dir}/packaging/systemd/gitviewer.service" "${staging}/packaging/systemd/gitviewer.service"
install -m 0644 "${project_dir}/packaging/systemd/gitviewer.env.example" "${staging}/packaging/systemd/gitviewer.env.example"
install -m 0644 "${project_dir}/packaging/reverse-proxy/Caddyfile.example" "${staging}/packaging/reverse-proxy/Caddyfile.example"
install -m 0644 "${project_dir}/config.example.yaml" "${staging}/config.example.yaml"

archive="${output_dir}/gitviewer-linux.tar.gz"
tar --sort=name --mtime='UTC 1970-01-01' --owner=0 --group=0 --numeric-owner \
  -C "${staging}" -czf "${archive}" .

(
  cd "${output_dir}"
  sha256sum "$(basename -- "${archive}")"
) >"${output_dir}/SHA256SUMS"

printf 'Created %s\n' "${archive}"
printf 'Created %s\n' "${output_dir}/SHA256SUMS"
