#!/usr/bin/env bash
set -euo pipefail

# Compute the next dated release version and write it, in sync, to VERSION,
# web/package.json, and api/openapi.yaml.
#
# Scheme: the first release on a day is YYYY.MM.DD with no suffix; each
# subsequent release the same day gets .1, .2, ... The suffix is derived from
# the release tags already published today (v<date>[.N]) plus the current
# VERSION, so re-running before a release has been tagged still advances.

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"
cd "${project_dir}"

today="$(date +%Y.%m.%d)"

# Best-effort: refresh tags so the suffix reflects already-published releases.
git fetch --tags --quiet 2>/dev/null || true

max=-1
consider() {
  # Map a bare version string for today to its suffix number and track the max.
  local candidate="$1" number
  if [[ "${candidate}" == "${today}" ]]; then
    number=0
  else
    local rest="${candidate#"${today}".}"
    [[ "${candidate}" == "${today}.${rest}" && "${rest}" =~ ^[0-9]+$ ]] || return 0
    number="${rest}"
  fi
  ((number > max)) && max="${number}"
  return 0
}

while IFS= read -r tag; do
  [[ -n "${tag}" ]] && consider "${tag#v}"
done < <(git tag --list "v${today}" "v${today}.*" 2>/dev/null)

consider "$(tr -d '[:space:]' < VERSION)"

if ((max < 0)); then
  new_version="${today}"
else
  new_version="${today}.$((max + 1))"
fi

# Write VERSION.
printf '%s\n' "${new_version}" > VERSION

# Update the first "version" key in web/package.json (the package version).
tmp_pkg="$(mktemp)"
awk -v value="${new_version}" '
  !done && /^[[:space:]]*"version"[[:space:]]*:/ {
    sub(/"version"[[:space:]]*:[[:space:]]*"[^"]*"/, "\"version\": \"" value "\"")
    done = 1
  }
  { print }
' web/package.json > "${tmp_pkg}"
mv "${tmp_pkg}" web/package.json

# Update the version inside the OpenAPI info: block only (there is another
# unrelated version: field deeper in the document).
tmp_api="$(mktemp)"
awk -v value="${new_version}" '
  /^info:[[:space:]]*$/ { in_info = 1; print; next }
  in_info && /^[^[:space:]]/ { in_info = 0 }
  in_info && !done && match($0, /^[[:space:]]+version:[[:space:]]*/) {
    print substr($0, 1, RLENGTH) value
    done = 1
    next
  }
  { print }
' api/openapi.yaml > "${tmp_api}"
mv "${tmp_api}" api/openapi.yaml

# Fail loudly if the three files did not end up in sync / valid.
"${script_dir}/check-version.sh" >/dev/null

printf 'Bumped version to %s (tag v%s).\n' "${new_version}" "${new_version}"
