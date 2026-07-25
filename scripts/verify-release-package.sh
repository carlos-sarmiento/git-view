#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"
archive="${1:-${project_dir}/dist/gitviewer-linux.tar.gz}"
checksums="${2:-${project_dir}/dist/SHA256SUMS}"
binary="${3:-${project_dir}/dist/gitviewer}"

archive="$(realpath -- "${archive}")"
checksums="$(realpath -- "${checksums}")"
binary="$(realpath -- "${binary}")"
test -s "${archive}"
test -s "${checksums}"
test -x "${binary}"

(
  cd "$(dirname -- "${checksums}")"
  sha256sum -c "$(basename -- "${checksums}")"
)

contents="$(tar -tzf "${archive}")"
for required in \
  ./bin/gitviewer \
  ./config.example.yaml \
  ./packaging/reverse-proxy/Caddyfile.example \
  ./packaging/systemd/gitviewer.service \
  ./packaging/systemd/gitviewer.env.example; do
  if ! grep -Fxq "${required}" <<<"${contents}"; then
    echo "Package is missing ${required}" >&2
    exit 1
  fi
done

if grep -Eq '^\./(\.git|web/node_modules|\.tmp)(/|$)' <<<"${contents}"; then
  echo "Package contains development-only files" >&2
  exit 1
fi

expected_binary_digest="$(sha256sum "${binary}" | awk '{ print $1 }')"
archived_binary_digest="$(tar -xOf "${archive}" ./bin/gitviewer | sha256sum | awk '{ print $1 }')"
if [[ -z "${expected_binary_digest}" || "${archived_binary_digest}" != "${expected_binary_digest}" ]]; then
  echo "Packaged binary does not match the checksummed production binary" >&2
  exit 1
fi

printf 'Verified %s\n' "${archive}"
