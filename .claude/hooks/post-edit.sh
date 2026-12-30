#!/usr/bin/env bash
# PostToolUse hook (Edit|Write): format and lint the Go file Claude just
# touched: gofmt -w, then golangci-lint on the file's package.
#
# The repository root is the working tree that holds the file, so an edit in
# a worktree is linted against that worktree. A golangci-lint finding exits 2,
# which routes the output back to Claude to fix before moving on. Anything
# else (another file type, a file outside this repository) is a no-op. Assumes
# go, golangci-lint and jq are on PATH: launch Claude Code from inside
# `devenv shell`.
set -uo pipefail

input=$(cat)
file=$(jq -r '.tool_input.file_path // empty' <<<"$input")
[ -n "$file" ] && [ -f "$file" ] || exit 0
file=$(realpath "$file") || exit 0
case "$file" in *.go) ;; *) exit 0 ;; esac

common_dir() { git -C "$1" rev-parse --path-format=absolute --git-common-dir 2>/dev/null; }

root=$(git -C "$(dirname "$file")" rev-parse --show-toplevel 2>/dev/null)
[ -n "$root" ] || exit 0
# Act only on this repository (the main checkout or one of its worktrees).
[ "$(common_dir "$root")" = "$(common_dir "${CLAUDE_PROJECT_DIR:-$PWD}")" ] || exit 0

gofmt -w "$file"
dir=$(dirname "$file")
rel=.
[ "$dir" = "$root" ] || rel="./${dir#"$root"/}"
if ! out=$(cd "$root" && golangci-lint run "$rel" 2>&1); then
  { echo "golangci-lint findings in $rel:"; echo "$out"; } >&2
  exit 2
fi
exit 0
