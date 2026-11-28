#!/usr/bin/env bash

# Prints the CHANGELOG.md section of a version, for the GitHub Release. The section starts at a
# heading like "## [0.1.0] - 2026-12-01" or "## 0.1.0" and ends at the next "## " heading.
# Fails if CHANGELOG.md has no such section, so a release can't go out without notes.
#
# A pre-release (0.1.0-rc.1) uses its own section if there is one, and otherwise the section of the
# version it leads up to (0.1.0), so release candidates don't need a section each.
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

# section prints the CHANGELOG.md section of version $1, without blank lines at its start and end.
section() {
    awk -v version="$1" '
        /^## / {
            if (found) exit
            heading = $0
            sub(/^## +\[?/, "", heading)
            split(heading, words, /[] ]/)
            if (words[1] == version) { found = 1; next }
        }
        found { print }
    ' CHANGELOG.md | sed -e '/./,$!d' | sed -e ':a' -e '/^\n*$/{$d;N;ba' -e '}'
}

notes="$(section "$version")"
release_version="${version%%-*}"
if [ -z "$notes" ] && [ "$release_version" != "$version" ]; then
    notes="$(section "$release_version")"
fi

if [ -z "$notes" ]; then
    echo "release-notes: CHANGELOG.md has no section for $version (a heading like \"## [$release_version] - <date>\")" >&2
    exit 1
fi
printf '%s\n' "$notes"
