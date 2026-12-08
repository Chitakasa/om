#!/bin/sh
# ==============================================================================
#  om installer for Linux and macOS   (Windows: install.ps1)
#    curl -fsSL https://github.com/Chitakasa/om/releases/latest/download/install.sh | sh
#    ./install.sh                from a checkout: builds with Go when Go is installed
#  In a terminal it asks where to install: only you, or all users (/usr/local/bin, sudo for that step only).
#  Scripts choose with --user (the default without a terminal) or --system:  ... | sh -s -- --system
#  om is one file: this puts it in ~/.local/bin (OM_BIN_DIR changes that), after checking its SHA-256 when it was
#  downloaded, and runs `om setup`. Settings, state and containers are per user either way. Re-running is safe.
# ==============================================================================
set -eu

OM_VERSION=""   # the release workflow writes the version into the copy it publishes

say()  { printf '  %s\n' "$*"; }
fail() { printf '  ✗ %s\n' "$*" >&2; exit 1; }
sha256() { if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -d' ' -f1; else shasum -a 256 "$1" | cut -d' ' -f1; fi; }

# main runs only once the whole script has arrived (it may be piped into sh)
main() {
    printf '\nom installer\n\n'
    [ "$(id -u)" -ne 0 ] || fail "Run the installer as yourself, not with sudo: om runs containers rootless under your user."
    case "$(uname -s)" in Linux) OS=linux ;; Darwin) OS=darwin ;; *) fail "Unsupported system $(uname -s) (Windows: install.ps1)." ;; esac
    case "$(uname -m)" in x86_64|amd64) ARCH=amd64 ;; aarch64|arm64) ARCH=arm64 ;; *) fail "Unsupported CPU $(uname -m)." ;; esac

    SRC=""   # a checkout, when this script is run from one
    if [ -f "$0" ]; then
        dir="$(cd "$(dirname "$0")" && pwd)"
        if [ -f "$dir/go.mod" ] && [ -f "$dir/core/compose.yml" ]; then SRC="$dir"; fi
    fi
    SCOPE=""
    for arg in "$@"; do
        case "$arg" in
            --system) SCOPE=system ;;
            --user) SCOPE=user ;;
            *) fail "Unknown option $arg (--user or --system)." ;;
        esac
    done
    # someone to ask: a script run in a terminal, or one piped into sh with a terminal behind it
    if [ -z "$SCOPE" ] && { { [ -f "$0" ] && [ -t 0 ]; } || { [ ! -f "$0" ] && (: </dev/tty) 2>/dev/null; }; }; then
        default=1
        [ ! -x "${OM_BIN_DIR:-/usr/local/bin}/om" ] || default=2     # keep how it is installed
        printf '  Where should om be installed?\n    1) only for you   %s\n    2) for all users  %s (asks sudo)\n  Settings and data stay per user either way.\n  Choice [%s]: ' \
            "${OM_BIN_DIR:-$HOME/.local/bin}" "${OM_BIN_DIR:-/usr/local/bin}" "$default"
        read -r answer </dev/tty || answer=""
        case "${answer:-$default}" in 1) SCOPE=user ;; 2) SCOPE=system ;; *) fail "Choose 1 or 2." ;; esac
    fi
    SUDO=""
    BIN_DIR="${OM_BIN_DIR:-$HOME/.local/bin}"
    if [ "$SCOPE" = system ]; then SUDO=sudo; BIN_DIR="${OM_BIN_DIR:-/usr/local/bin}"; fi
    [ -z "$SUDO" ] || command -v sudo >/dev/null 2>&1 || fail "--system needs sudo."
    OM_BIN="$BIN_DIR/om"
    [ -n "$SUDO" ] || mkdir -p "$BIN_DIR"
    if [ -e "$OM_BIN" ] && [ ! -L "$OM_BIN" ] && ! grep -q "om-wrapper" "$OM_BIN" 2>/dev/null; then
        case "$("$OM_BIN" version 2>/dev/null || true)" in "om "*) ;; *) fail "$OM_BIN exists and is not om; remove it and re-run." ;; esac
    fi

    WORK="$(mktemp -d)"
    trap 'rm -rf "$WORK"' EXIT
    fetch() { # <name> <output file>: a release file, only if its SHA-256 is the listed one
        if [ ! -f "$WORK/SHA256SUMS" ]; then
            curl -fsSL "$BASE/SHA256SUMS" -o "$WORK/SHA256SUMS" || fail "Could not download $BASE/SHA256SUMS (is the release published?)."
        fi
        curl -fsSL "$BASE/$1" -o "$WORK/$1" || fail "Could not download $BASE/$1."
        want="$(awk -v f="$1" '$2 == f || $2 == "*" f {print $1}' "$WORK/SHA256SUMS")"
        if [ -z "$want" ] || [ "$want" != "$(sha256 "$WORK/$1")" ]; then fail "Checksum mismatch for $1: not installing it."; fi
        mv "$WORK/$1" "$2"
    }
    get() { # <os> <output file>
        if [ -n "$SRC" ] && command -v go >/dev/null 2>&1; then
            (cd "$SRC" && CGO_ENABLED=0 GOOS="$1" GOARCH="$ARCH" go build -trimpath -ldflags="-s -w" -o "$2" ./cmd/om) \
                || fail "go build failed (om needs a Go toolchain matching go.mod)."
        else
            command -v curl >/dev/null 2>&1 || fail "curl is needed to download om."
            fetch "om-$1-$ARCH" "$2"
        fi
    }

    if [ -z "$SRC" ] || ! command -v go >/dev/null 2>&1; then
        version="$OM_VERSION"
        [ -n "$version" ] || [ -z "$SRC" ] || version="$(sed -n 's/^const Version = "\(.*\)"$/\1/p' "$SRC/internal/state/state.go")"
        if [ -z "$version" ] && [ -z "${OM_RELEASE_URL:-}" ]; then
            latest="$(curl -fsSLI -o /dev/null -w '%{url_effective}' https://github.com/Chitakasa/om/releases/latest || true)"
            case "$latest" in */tag/v*) version="${latest##*/tag/v}" ;; *) fail "No release is published yet: build from a checkout with Go." ;; esac
        fi
        BASE="${OM_RELEASE_URL:-https://github.com/Chitakasa/om/releases/download/v$version}"
    fi

    # the engine runs in a Linux VM on macOS: the dashboard container needs a Linux build next to the binary
    if [ "$OS" = darwin ]; then
        get linux "$WORK/linux"
    fi
    get "$OS" "$WORK/om"
    chmod 0755 "$WORK/om"
    [ -z "$SUDO" ] || { say "Installing for all users into $BIN_DIR (sudo)."; sudo mkdir -p "$BIN_DIR"; }
    put() { # <file> <destination>: replaced in one step, never written through an older wrapper or link
        $SUDO install -m 0755 "$1" "$2.new" && $SUDO mv -f "$2.new" "$2" || fail "Could not install $2."
    }
    [ "$OS" != darwin ] || put "$WORK/linux" "$BIN_DIR/om-linux-$ARCH"
    if [ -n "$SRC" ]; then mkdir -p "$SRC/build" && cp "$WORK/om" "$SRC/build/om.new" && mv -f "$SRC/build/om.new" "$SRC/build/om"; fi
    put "$WORK/om" "$OM_BIN"
    own="$HOME/.local/bin/om"      # an older per-user install would come first on PATH
    if [ -n "$SUDO" ] && [ "$own" != "$OM_BIN" ] && { [ -e "$own" ] || [ -L "$own" ]; }; then
        if grep -q "om-wrapper" "$own" 2>/dev/null || case "$("$own" version 2>/dev/null || true)" in "om "*) true ;; *) false ;; esac; then
            rm -f "$own" && say "✓ Removed the older per-user $own"
        fi
    fi
    say "✓ Installed: $OM_BIN ($("$OM_BIN" version))"

    unset OM_HOME                    # an older install set it: the binary now carries its own files

    # tab completion where each shell looks for it; a file of that name that is not om's is left alone
    if [ -n "$SUDO" ]; then share=/usr/local/share; fishdir="$share/fish/vendor_completions.d"
    else share="${XDG_DATA_HOME:-$HOME/.local/share}"; fishdir="${XDG_CONFIG_HOME:-$HOME/.config}/fish/completions"; fi
    complete_for() { # <shell> <file>
        command -v "$1" >/dev/null 2>&1 || return 0
        if [ -e "$2" ] && ! grep -qE "om tab completion|^_arguments '1:command:\(add auth |^complete -W \"add auth |__fish_use_subcommand' -a 'add auth " "$2" 2>/dev/null; then
            say "Tab completion for $1 not installed: $2 is not om's."; return 0
        fi
        { "$OM_BIN" completion "$1" > "$WORK/completion" && $SUDO mkdir -p "$(dirname "$2")" &&
            $SUDO install -m 0644 "$WORK/completion" "$2"; } || { say "Tab completion for $1 was not installed."; return 0; }
        say "✓ Tab completion for $1 (new terminals)"
        if [ "$1" = zsh ] && [ -z "$SUDO" ]; then
            say "  zsh needs this in ~/.zshrc before compinit: fpath=(\"$(dirname "$2")\" \$fpath)"
        fi
    }
    complete_for zsh "$share/zsh/site-functions/_om"
    complete_for bash "$share/bash-completion/completions/om"
    complete_for fish "$fishdir/om.fish"
    # piped from curl, the questions come from the terminal; a script run with no input stays without questions
    # an unfinished setup (no engine yet) has said what is missing; om itself is installed
    if [ ! -f "$0" ] && (: </dev/tty) 2>/dev/null; then "$OM_BIN" setup </dev/tty; else "$OM_BIN" setup; fi ||
        say "om is installed; setup is not finished (see above)."
}

main "$@"
