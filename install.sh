#!/bin/sh

# Installs ldev and localdevcollector from a GitHub Release:
#
#   curl -fsSL https://localdev.build/install.sh | bash
#
# It downloads the tarball for this OS and CPU, checks it against checksums.txt, and puts both
# binaries in the same directory (ldev looks for localdevcollector next to itself). Running it
# again upgrades, or installs the version in LDEV_VERSION.
#
# Settings (environment variables):
#   LDEV_VERSION      the version to install, like 0.1.0 (default: the latest release)
#   LDEV_INSTALL_DIR  where to put the binaries (default: /usr/local/bin if you can write to it,
#                     otherwise ~/.local/bin)
#   LDEV_DOWNLOAD_URL where the tarballs and checksums.txt are (default: the GitHub Release of
#                     LDEV_VERSION); for mirrors and for testing
#
# This is POSIX sh, so `curl … | sh` works as well. Everything is in main(), which runs only once
# the whole script has downloaded.

set -eu

REPOSITORY="localdev-build/localdev"

say() {
    printf 'ldev install: %s\n' "$*"
}

fail() {
    printf 'ldev install: error: %s\n' "$*" >&2
    exit 1
}

need() {
    command -v "$1" >/dev/null 2>&1 || fail "$1 is needed, and isn't installed"
}

detect_os() {
    case "$(uname -s)" in
        Darwin) echo darwin ;;
        Linux) echo linux ;;
        *) fail "localdev runs on macOS and Linux, not on $(uname -s)" ;;
    esac
}

detect_arch() {
    machine="$(uname -m)"
    case "$machine" in
        x86_64 | amd64)
            # A shell under Rosetta on an Apple Silicon Mac reports x86_64; install the native build.
            if [ "$(uname -s)" = Darwin ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then
                echo arm64
            else
                echo amd64
            fi
            ;;
        arm64 | aarch64) echo arm64 ;;
        *) fail "localdev runs on amd64 and arm64 CPUs, not on $machine" ;;
    esac
}

# latest_version asks GitHub which release is the latest: /releases/latest redirects to its tag.
latest_version() {
    url="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPOSITORY/releases/latest")" ||
        fail "couldn't find the latest release at https://github.com/$REPOSITORY/releases (no release yet, or GitHub can't be reached); set LDEV_VERSION to install a given version"
    tag="${url##*/}"
    case "$tag" in
        v[0-9]*) echo "${tag#v}" ;;
        *) fail "couldn't find the latest release at https://github.com/$REPOSITORY/releases" ;;
    esac
}

sha256_of() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | cut -d ' ' -f 1
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$1" | cut -d ' ' -f 1
    else
        fail "sha256sum or shasum is needed to check the download"
    fi
}

default_install_dir() {
    if [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; then
        echo /usr/local/bin
    else
        echo "$HOME/.local/bin"
    fi
}

main() {
    need curl
    need tar
    need uname

    os="$(detect_os)"
    arch="$(detect_arch)"
    version="${LDEV_VERSION:-}"
    version="${version#v}"
    if [ -z "$version" ]; then
        [ -z "${LDEV_DOWNLOAD_URL:-}" ] || fail "set LDEV_VERSION as well as LDEV_DOWNLOAD_URL"
        version="$(latest_version)"
    fi
    download_url="${LDEV_DOWNLOAD_URL:-https://github.com/$REPOSITORY/releases/download/v$version}"
    archive="ldev_${version}_${os}_${arch}.tar.gz"
    install_dir="${LDEV_INSTALL_DIR:-$(default_install_dir)}"

    temp="$(mktemp -d 2>/dev/null || mktemp -d -t ldev-install)"
    trap 'rm -rf "$temp"' EXIT
    trap 'exit 130' INT TERM

    say "downloading ldev $version for $os/$arch"
    curl -fsSL --proto '=https,http' -o "$temp/$archive" "$download_url/$archive" ||
        fail "couldn't download $download_url/$archive (is $version a released version?)"
    curl -fsSL --proto '=https,http' -o "$temp/checksums.txt" "$download_url/checksums.txt" ||
        fail "couldn't download $download_url/checksums.txt"

    expected="$(awk -v name="$archive" '$2 == name || $2 == "*" name { print $1 }' "$temp/checksums.txt")"
    [ -n "$expected" ] || fail "checksums.txt has no entry for $archive"
    actual="$(sha256_of "$temp/$archive")"
    [ "$actual" = "$expected" ] || fail "the download is corrupt: its SHA-256 is $actual, checksums.txt says $expected"

    mkdir -p "$temp/unpacked"
    tar -xzf "$temp/$archive" -C "$temp/unpacked"
    for binary in ldev localdevcollector; do
        [ -f "$temp/unpacked/$binary" ] || fail "$archive has no $binary"
    done

    mkdir -p "$install_dir" 2>/dev/null ||
        fail "can't create $install_dir; set LDEV_INSTALL_DIR to a directory you can write to"
    [ -w "$install_dir" ] ||
        fail "can't write to $install_dir; set LDEV_INSTALL_DIR to a directory you can write to"
    # Copy, then rename over the old binary, so an ldev that is running keeps working.
    for binary in ldev localdevcollector; do
        cp "$temp/unpacked/$binary" "$install_dir/.$binary.new"
        chmod 755 "$install_dir/.$binary.new"
        mv -f "$install_dir/.$binary.new" "$install_dir/$binary"
    done

    installed="$("$install_dir/ldev" -version 2>/dev/null)" ||
        fail "installed into $install_dir, but $install_dir/ldev doesn't run"
    say "installed ldev $installed and localdevcollector into $install_dir"

    case ":$PATH:" in
        *":$install_dir:"*)
            found="$(command -v ldev 2>/dev/null || true)"
            if [ -n "$found" ] && [ "$found" != "$install_dir/ldev" ]; then
                say "note: $found comes first in your PATH; remove it, or run $install_dir/ldev"
            fi
            ;;
        *)
            say "$install_dir isn't in your PATH. Add it, e.g. in ~/.zshrc or ~/.bashrc:"
            say "    export PATH=\"$install_dir:\$PATH\""
            ;;
    esac
    say "get started: https://docs.localdev.build"
}

main "$@"
