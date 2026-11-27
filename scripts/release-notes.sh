#!/usr/bin/env bash

# Prints the CHANGELOG.md section of a version, for the GitHub Release. The section starts at a
# heading like "## [0.1.0] - 2026-12-01" or "## 0.1.0" and ends at the next "## " heading.
# Fails if CHANGELOG.md has no such section, so a release can't go out without notes.
#
# Usage: scripts/release-notes.sh 0.1.0

set -euo pipefail

cd "$(dirname "$0")/.."
version="${1:?usage: $0 <version, e.g. 0.1.0>}"
version="${version#v}"

if [ ! -f CHANGELOG.md ]; then
    echo "release-notes: CHANGELOG.md doesn't exist" >&2
    exit 1
fi

notes="$(awk -v version="$version" '
    /^## / {
        if (found) exit
        heading = $0
        sub(/^## +\[?/, "", heading)
        split(heading, words, /[] ]/)
        if (words[1] == version) { found = 1; next }
    }
    found { print }
' CHANGELOG.md)"

# Trim blank lines at the start and end.
notes="$(printf '%s\n' "$notes" | sed -e '/./,$!d' | sed -e ':a' -e '/^\n*$/{$d;N;ba' -e '}')"

if [ -z "$notes" ]; then
    echo "release-notes: CHANGELOG.md has no section for $version (a heading like \"## [$version] - <date>\")" >&2
    exit 1
fi
printf '%s\n' "$notes"
