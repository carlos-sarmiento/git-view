#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
project_dir="$(cd -- "${script_dir}/.." && pwd)"
runtime_dir="${GITVIEWER_E2E_DIR:-${project_dir}/.tmp/e2e}"
port="${GITVIEWER_E2E_PORT:-7411}"

case "${runtime_dir}" in
  "${project_dir}/.tmp/"*) ;;
  *)
    echo "GITVIEWER_E2E_DIR must remain below ${project_dir}/.tmp" >&2
    exit 1
    ;;
esac

rm -rf -- "${runtime_dir}"
mkdir -p "${runtime_dir}/root" "${runtime_dir}/state" "${runtime_dir}/remotes" "${runtime_dir}/fixtures"

create_repository() {
  local path="$1"
  mkdir -p "${path}"
  git -C "${path}" init --initial-branch=main --quiet
  git -C "${path}" config user.name "GitViewer E2E"
  git -C "${path}" config user.email "gitviewer-e2e@example.invalid"
  git -C "${path}" config commit.gpgsign false
}

commit_file() {
  local repository="$1"
  local file="$2"
  local contents="$3"
  local message="$4"
  printf '%s\n' "${contents}" >"${repository}/${file}"
  git -C "${repository}" add -- "${file}"
  git -C "${repository}" commit --quiet -m "${message}"
}

create_conflicted_repository() {
  local repository="$1"
  create_repository "${repository}"
  commit_file "${repository}" conflict.txt "shared base" "Conflict base"
  git -C "${repository}" switch --quiet -c incoming
  commit_file "${repository}" conflict.txt "incoming branch" "Incoming conflict"
  local incoming_commit
  incoming_commit="$(git -C "${repository}" rev-parse HEAD)"
  git -C "${repository}" switch --quiet main
  commit_file "${repository}" conflict.txt "main branch" "Main conflict"
  if git -C "${repository}" cherry-pick "${incoming_commit}" >/dev/null 2>&1; then
    echo "Expected conflict fixture cherry-pick to stop" >&2
    exit 1
  fi
}

alpha="${runtime_dir}/root/alpha-live"
create_repository "${alpha}"
printf 'base line\n' >"${alpha}/mixed.txt"
printf 'watch baseline\n' >"${alpha}/watch.txt"
printf 'discard baseline\n' >"${alpha}/discard-me.txt"
printf 'deleted first line\ndeleted second line\ndeleted third line\n' >"${alpha}/deleted-full.txt"
printf 'short baseline\n' >"${alpha}/wrap-long.txt"
printf '# Alpha Live\n' >"${alpha}/README.md"
mkdir -p "${alpha}/web/src/app"
printf 'export const appName = "GitViewer";\n' >"${alpha}/web/src/app/App.tsx"
git -C "${alpha}" add -- README.md deleted-full.txt discard-me.txt mixed.txt watch.txt wrap-long.txt web/src/app/App.tsx
git -C "${alpha}" commit --quiet -m "Initial alpha fixture"
git -C "${alpha}" worktree add --quiet -b linked-e2e "${runtime_dir}/root/alpha-linked"
printf 'base line\nstaged line\n' >"${alpha}/mixed.txt"
git -C "${alpha}" add -- mixed.txt
printf 'unstaged line\n' >>"${alpha}/mixed.txt"
printf 'new first line\nnew second line\nnew third line\n' >"${alpha}/stage-me.txt"
printf 'discard this edit\n' >>"${alpha}/discard-me.txt"
printf '%s\n' 'long-change: abcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyzabcdefghijklmnopqrstuvwxyz' >"${alpha}/wrap-long.txt"
rm -- "${alpha}/deleted-full.txt"

beta="${runtime_dir}/root/beta-clean"
create_repository "${beta}"
printf '# Beta Clean\n' >"${beta}/README.md"
git -C "${beta}" add -- README.md
git -C "${beta}" commit --quiet -m "Initial beta fixture"

commit_workflow="${runtime_dir}/root/commit-workflow"
create_repository "${commit_workflow}"
commit_file "${commit_workflow}" tracked.txt "tracked baseline" "Initial commit workflow"
printf 'tracked change for commit all\n' >"${commit_workflow}/tracked.txt"
printf 'remove through GitViewer\n' >"${commit_workflow}/delete-untracked.txt"

publish_remote="${runtime_dir}/remotes/publish-ready.git"
git init --bare --initial-branch=main --quiet "${publish_remote}"
publish_ready="${runtime_dir}/root/publish-ready"
create_repository "${publish_ready}"
commit_file "${publish_ready}" README.md "publish ready" "Initial publish fixture"
git -C "${publish_ready}" remote add origin "${publish_remote}"

flow_remote="${runtime_dir}/remotes/remote-flow.git"
git init --bare --initial-branch=main --quiet "${flow_remote}"
flow_seed="${runtime_dir}/fixtures/remote-flow-seed"
create_repository "${flow_seed}"
commit_file "${flow_seed}" README.md "remote flow" "Initial remote flow"
git -C "${flow_seed}" remote add origin "${flow_remote}"
git -C "${flow_seed}" push --quiet -u origin main
git clone --quiet "${flow_remote}" "${runtime_dir}/root/remote-flow"
git -C "${runtime_dir}/root/remote-flow" config user.name "GitViewer E2E"
git -C "${runtime_dir}/root/remote-flow" config user.email "gitviewer-e2e@example.invalid"
git clone --quiet "${flow_remote}" "${runtime_dir}/fixtures/remote-flow-peer"
git -C "${runtime_dir}/fixtures/remote-flow-peer" config user.name "GitViewer E2E Peer"
git -C "${runtime_dir}/fixtures/remote-flow-peer" config user.email "gitviewer-peer@example.invalid"

create_conflicted_repository "${runtime_dir}/root/conflict-abort"
create_conflicted_repository "${runtime_dir}/root/conflict-continue"

cat >"${runtime_dir}/config.yaml" <<EOF
listen_address: "127.0.0.1:${port}"
database_path: "${runtime_dir}/state/gitviewer.db"
repository_roots:
  - id: "e2e-root"
    name: "E2E repositories"
    path: "${runtime_dir}/root"
exclusions: []
full_scan_interval: "1h"
dashboard_status_refresh_interval: "1s"
active_repository_refresh_debounce: "100ms"
git_operation_timeout: "10s"
maximum_diff_bytes: 1048576
maximum_diff_lines: 10000
maximum_file_view_bytes: 1048576
operation_log_retention: "1h"
trusted_proxy:
  hosts:
    - "127.0.0.1:${port}"
    - "localhost:${port}"
  origins:
    - "http://127.0.0.1:${port}"
    - "http://localhost:${port}"
EOF

(
  cd "${project_dir}/web"
  bun run build
)
go build -trimpath -o "${runtime_dir}/gitviewer" "${project_dir}/cmd/gitviewer"

exec "${runtime_dir}/gitviewer" --config "${runtime_dir}/config.yaml"
