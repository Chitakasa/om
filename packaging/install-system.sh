#!/bin/sh
# Puts om into a system tree: the binary in $PREFIX/bin, the program files in $PREFIX/share/om. Settings, state and
# containers stay with each user. For packagers; `install.sh` is the install that needs no root.
#   CGO_ENABLED=0 go build -o build/om ./cmd/om
#   sudo PREFIX=/usr/local packaging/install-system.sh        (DESTDIR=<root> stages a package)
set -eu
src="$(cd "$(dirname "$0")/.." && pwd)"
PREFIX="${PREFIX:-/usr/local}"
DESTDIR="${DESTDIR:-}"
bin="${OM_BINARY:-$src/build/om}"
[ -x "$bin" ] || { echo "Build first: CGO_ENABLED=0 go build -o build/om ./cmd/om" >&2; exit 1; }

# only the files git tracks, when this is a checkout: never anything a machine wrote there
list() {
    if [ -d "$src/.git" ]; then git -c safe.directory="$src" -C "$src" ls-files -- core docs README.md CHANGELOG.md
    else (cd "$src" && find core docs README.md CHANGELOG.md -type f)
    fi
}
files="$(list)"
[ -n "$files" ] || { echo "No program files found in $src." >&2; exit 1; }

umask 022
mkdir -p "$DESTDIR$PREFIX/bin" "$DESTDIR$PREFIX/share/om" "$DESTDIR$PREFIX/share/licenses/om"
install -m 755 "$bin" "$DESTDIR$PREFIX/bin/om"
printf '%s\n' "$files" | while IFS= read -r f; do
    mkdir -p "$DESTDIR$PREFIX/share/om/$(dirname "$f")"
    install -m 644 "$src/$f" "$DESTDIR$PREFIX/share/om/$f"
done
install -m 644 "$src/LICENSE" "$DESTDIR$PREFIX/share/licenses/om/LICENSE"
echo "om installed: $DESTDIR$PREFIX/bin/om, program files in $DESTDIR$PREFIX/share/om"
