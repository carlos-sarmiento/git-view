#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"

canonical_version="$(tr -d '[:space:]' < "${project_dir}/VERSION")"
web_version="$({
  awk -F'"' '$2 == "version" { print $4; exit }' "${project_dir}/web/package.json"
})"
openapi_version="$({
  awk '
    /^info:[[:space:]]*$/ { in_info = 1; next }
    in_info && /^[^[:space:]]/ { in_info = 0 }
    in_info && /^[[:space:]]+version:[[:space:]]*/ {
      version = $0
      sub(/^[[:space:]]+version:[[:space:]]*/, "", version)
      gsub(/^\047|\047$/, "", version)
      gsub(/^"|"$/, "", version)
      print version
      exit
    }
  ' "${project_dir}/api/openapi.yaml"
})"

if [[ ! "${canonical_version}" =~ ^[0-9]{4}\.(0[1-9]|1[0-2])\.(0[1-9]|[12][0-9]|3[01])(\.[0-9]+)?$ ]]; then
  echo "VERSION is not a valid dated version (YYYY.MM.DD[.N]): ${canonical_version:-<empty>}" >&2
  exit 1
fi

status=0
if [[ "${web_version}" != "${canonical_version}" ]]; then
  echo "web/package.json version ${web_version:-<missing>} does not match VERSION ${canonical_version}" >&2
  status=1
fi
if [[ "${openapi_version}" != "${canonical_version}" ]]; then
  echo "api/openapi.yaml version ${openapi_version:-<missing>} does not match VERSION ${canonical_version}" >&2
  status=1
fi
if ((status != 0)); then
  exit "${status}"
fi

printf 'Version files are synchronized at %s.\n' "${canonical_version}"
