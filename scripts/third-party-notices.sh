#!/usr/bin/env bash

# Writes the licence and notice files of everything that ships inside ldev and localdevcollector to
# one file (default: THIRD_PARTY_NOTICES.txt at the repository root):
#   - the Go modules linked into ldev and into localdevcollector, on Linux and macOS
#   - the npm packages the UI depends on at run time (they are bundled into ldev), including the
#     Inter font
# The release archives include it. Run it after `npm ci` in frontend/ and with the Go module cache
# filled (any go build does that).

set -euo pipefail

cd "$(dirname "$0")/.."
output="${1:-THIRD_PARTY_NOTICES.txt}"

# Licence and notice file names, as Go modules and npm packages name them.
license_files() {
    find "$1" -maxdepth 1 -type f \( -iname 'LICEN[CS]E*' -o -iname 'COPYING*' -o -iname 'NOTICE*' \
        -o -iname 'OFL*' \) | sort
}

# go_modules prints "path version dir" for every module whose packages the main package in $1 links,
# for each target OS. The main module itself is left out.
go_modules() {
    local dir="$1" goos
    for goos in linux darwin; do
        (cd "$dir" && GOOS="$goos" CGO_ENABLED=0 go list -deps \
            -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}' .)
    done | sort -u
}

# append_package writes a package's licence files. declared_license is the licence an npm package
# states in its package.json: it is used when the package ships no licence file of its own, with
# the licence files of the code it vendors (victory-vendor, for example, vendors parts of d3).
append_package() { # name, version, dir, [declared_license]
    local files note=""
    files="$(license_files "$3")"
    if [ -z "$files" ] && [ -n "${4:-}" ]; then
        note="Licence: $4 (as declared in its package.json; the package has no licence file of its own)"
        files="$(find "$3" -mindepth 2 -maxdepth 3 -type f -not -path "$3/node_modules/*" \
            \( -iname 'LICEN[CS]E*' -o -iname 'COPYING*' -o -iname 'NOTICE*' \) | sort)"
    fi
    if [ -z "$files" ] && [ -z "$note" ]; then
        echo "third-party-notices: no licence file found for $1 $2 in $3" >&2
        exit 1
    fi
    {
        printf '%s\n%s %s\n%s\n\n' "================================================================================" "$1" "$2" "================================================================================"
        [ -n "$note" ] && printf '%s\n\n' "$note"
        [ -n "$files" ] && while IFS= read -r file; do
            printf -- '--- %s ---\n\n' "${file#"$3"/}"
            cat "$file"
            printf '\n'
        done <<< "$files"
        printf '\n'
    } >> "$output"
}

{
    echo "Third-party software in localdev"
    echo
    echo "ldev and localdevcollector include the software listed below. Each entry has its licence"
    echo "and notice files as published by its authors. localdev itself is licensed under the GNU"
    echo "General Public License v3.0; see LICENSE."
    echo
} > "$output"

echo "## Go modules in ldev" >> "$output"
echo >> "$output"
while read -r path version dir; do
    append_package "$path" "$version" "$dir"
done < <(go_modules .)

echo "## Go modules in localdevcollector" >> "$output"
echo >> "$output"
while read -r path version dir; do
    append_package "$path" "$version" "$dir"
done < <(go_modules collector)

echo "## npm packages in the web UI" >> "$output"
echo >> "$output"
if [ ! -d frontend/node_modules ]; then
    echo "third-party-notices: run npm ci in frontend/ first" >&2
    exit 1
fi
# --omit=dev leaves out the build tools; what remains can end up in the bundle.
while IFS= read -r dir; do
    [ "$dir" = "$PWD/frontend" ] && continue
    name="$(node -p 'require(process.argv[1]).name' "$dir/package.json")"
    version="$(node -p 'require(process.argv[1]).version' "$dir/package.json")"
    declared="$(node -p 'require(process.argv[1]).license || ""' "$dir/package.json")"
    append_package "$name" "$version" "$dir" "$declared"
done < <(cd frontend && npm ls --omit=dev --all --parseable 2>/dev/null | sort -u)

echo "third-party-notices: wrote $output ($(grep -c '^================================================================================$' "$output" | awk '{print $1/2}') packages)"
