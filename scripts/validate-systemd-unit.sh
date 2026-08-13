#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"
binary="${1:-${project_dir}/dist/gitviewer}"
unit="${project_dir}/packaging/systemd/gitviewer.service"

if [[ ! -x "${binary}" ]]; then
  echo "GitViewer binary is missing or not executable: ${binary}" >&2
  exit 1
fi
if grep -Eq '^(User|Group)=' "${unit}"; then
  echo "User unit must not set User= or Group=" >&2
  exit 1
fi
grep -Fq 'WorkingDirectory=%h/.local/state/gitviewer' "${unit}"
grep -Fq 'Environment="SSH_AUTH_SOCK=%h/.ssh/ssh_auth_sock"' "${unit}"
grep -Fq 'ExecStart=%h/.local/bin/gitviewer --config %h/.config/gitviewer/conf.yaml' "${unit}"
grep -Fq 'Restart=on-failure' "${unit}"
if grep -Eq '^(NoNewPrivileges|PrivateTmp)=' "${unit}"; then
  echo "User unit must share the user's normal login context" >&2
  exit 1
fi
grep -Fq 'WantedBy=default.target' "${unit}"

if ! command -v systemd-analyze >/dev/null 2>&1; then
  echo "systemd-analyze is required for unit verification" >&2
  exit 1
fi

target="${HOME}/.local/bin/gitviewer"
state_dir="${HOME}/.local/state/gitviewer"
backup=""
created_state=false
if [[ -e "${target}" ]]; then
  backup="$(mktemp --tmpdir="$(dirname -- "${target}")" .gitviewer.validate.XXXXXX)"
  rm -f -- "${backup}"
  mv -- "${target}" "${backup}"
fi
if [[ ! -d "${state_dir}" ]]; then
  created_state=true
fi
cleanup() {
  if [[ -n "${backup}" ]]; then
    mv -f -- "${backup}" "${target}"
  else
    rm -f -- "${target}"
  fi
  if [[ "${created_state}" == true ]]; then
    rmdir -- "${state_dir}" 2>/dev/null || true
  fi
}
trap cleanup EXIT

install -d "$(dirname -- "${target}")" "${state_dir}"
install -m 0755 "${binary}" "${target}"
if command -v systemctl >/dev/null 2>&1 && systemctl --user show-environment >/dev/null 2>&1; then
  systemd-analyze --user verify "${unit}"
else
  systemd-analyze verify "${unit}"
fi

printf 'Verified %s\n' "${unit}"
