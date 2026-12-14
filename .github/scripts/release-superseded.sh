#!/usr/bin/env bash
# release-superseded.sh — print "true" if main has moved past this run's
# commit with a commit that starts its own Release run, else "false".
#
# Usage: release-superseded.sh <commit-sha> [<main-ref>]
#   <main-ref> defaults to origin/main; the caller fetches it first.
#
# Every push to main starts a Release run, and the runs are serialized. If
# main gained a newer triggering commit after <commit-sha>, that commit's run
# will release this one too, so this run can stand down: its own release
# would only race the newer run and be rejected as non-fast-forward.
#
# A commit triggers a Release run unless it matches release.yml's filters:
# it only touches CHANGELOG.md and VERSION (paths-ignore — the release
# commits these runs push are exactly that), or its message has [skip ci].
# Keep this in step with release.yml.
set -euo pipefail

# max_commits caps the scan. A Release run checks main right after its own
# merge, so the range is a handful of commits; the cap guards a bad ref.
readonly max_commits=1000

if [[ $# -lt 1 || $# -gt 2 ]]; then
  echo "usage: release-superseded.sh <commit-sha> [<main-ref>]" >&2
  exit 2
fi
sha=$1
main=${2:-origin/main}

# No pipes into `grep -q` below: under pipefail, grep exiting at its first
# match can SIGPIPE the writer and turn a match into a failed pipeline.
while read -r commit; do
  [[ -z "$commit" ]] && continue
  message=$(git log -1 --format=%B "$commit")
  [[ "$message" == *"[skip ci]"* ]] && continue
  files=$(git diff-tree --no-commit-id --name-only -r "$commit")
  # A commit with no file changes counts as not triggering: if that is wrong,
  # the worst case is a red run, never a skipped release.
  if [[ -n "$files" ]] && grep -qvxE 'CHANGELOG\.md|VERSION' <<<"$files"; then
    echo true
    exit 0
  fi
done < <(git rev-list --max-count="$max_commits" "$sha..$main")
echo false
