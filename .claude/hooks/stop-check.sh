#!/usr/bin/env bash
# Stop hook: when Claude finishes a turn with Go files changed, check that the
# module still builds and vets.
#
# Not the tests: the hard gate is the pre-push git hook in devenv.nix. On
# failure it blocks once (exit 2) to nudge a fix; `stop_hook_active` guards
# against a loop.
set -uo pipefail

input=$(cat)
active=$(jq -r '.stop_hook_active // false' <<<"$input")
cwd=$(jq -r '.cwd // empty' <<<"$input")

root=$(git -C "${cwd:-${CLAUDE_PROJECT_DIR:-$PWD}}" rev-parse --show-toplevel 2>/dev/null) || exit 0
git -C "$root" status --porcelain -uall | grep -qE '\.go$' || exit 0

if out=$( (cd "$root" && go build ./... && go vet ./...) 2>&1); then
  exit 0
fi
[ "$active" = "true" ] && { echo "(checks still failing; not blocking again to avoid a loop)" >&2; exit 0; }
{ echo "go build / go vet failed:"; echo "$out"; } >&2
exit 2
