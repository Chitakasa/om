#!/bin/bash
# usage: fakebin.sh <dir> — builds the fake engine as <dir>/podman and <dir>/ip, plus logging stubs for the host tools om
# calls with sudo (systemctl, loginctl, sudo, ...): nothing the scenario runs reaches the real ones.
set -e
dir=$1
mkdir -p "$dir"
here=$(cd "$(dirname "$0")" && pwd)
(cd "$here/../.." && go build -o "$dir/podman" ./testdata/e2e/fakeengine)
cp "$dir/podman" "$dir/ip"
for t in sudo systemctl loginctl crontab notify-send launchctl schtasks; do
    # FAKE_HOST_FAIL_AT=k (with FAKE_HOST_COUNT, a file) makes the k-th call of any of these fail: the host proof
    printf '#!/bin/sh\necho "%s $*" >> "${FAKE_LOG:-/dev/null}"\nif [ -n "$FAKE_HOST_FAIL_AT" ]; then\n  n=$(cat "$FAKE_HOST_COUNT" 2>/dev/null || echo 0); n=$((n+1)); echo $n > "$FAKE_HOST_COUNT"\n  if [ "$n" = "$FAKE_HOST_FAIL_AT" ]; then echo "injected failure" >&2; exit 1; fi\nfi\nexit 0\n' "$t" > "$dir/$t"
    chmod +x "$dir/$t"
done
