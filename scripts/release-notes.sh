#!/bin/sh
# Release notes for TAG, in the shape of a GoReleaser changelog: the commits
# since the previous version tag (all of them for the first release), oldest first,
# grouped into Features, Fixes and Other by their Conventional Commit type. Merge
# commits are dropped.
# Usage: scripts/release-notes.sh <tag>
set -eu
tag="$1"
prev="$(git describe --tags --abbrev=0 --match 'v*' "$tag^" 2>/dev/null || true)"
echo "## Changelog"
git log --reverse --no-merges --format='%H %s' "${prev:+$prev..}$tag" |
  awk '
    { subject = substr($0, index($0, " ") + 1) }
    subject ~ /^Merge / { next }
    subject ~ /^feat(\(.+\))?!?:/ { f = f "* " $0 "\n"; next }
    subject ~ /^fix(\(.+\))?!?:/ { x = x "* " $0 "\n"; next }
    { o = o "* " $0 "\n" }
    END {
      if (f != "") printf "### Features\n%s\n", f
      if (x != "") printf "### Fixes\n%s\n", x
      if (o != "") printf "### Other\n%s\n", o
    }'
