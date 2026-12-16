#!/usr/bin/env bash
# The real-engine check (docs/adr/0011-the-proof.md, "Real engine"): builds om from source, starts a SECOND core
# (OM_CORE_PREFIX=tst, scratch state and config) on the real Podman, and runs a workspace of 26 compose shapes through
# om's own overrides (networks, egress, limits, volumes, builds, init jobs, anchors, ...) and the whole lifecycle:
# start, restart, stop, backup, restore, preview, rename, deinit, and a stop the engine only pretends to do.
#
#   bash testdata/e2e/realengine.sh        # about 15 minutes; needs podman, git, curl, script, free ports
#
# It never touches your core (om_*), your workspaces or your systemd units: it records their ids and checksums first
# and proves at the end that they are unchanged. Host commands (boot, autosync, schedule, firewall, uninstall) cannot
# run under a second core and are proven with stand-ins only (TestProofHostCommandsAtEveryCallPoint).
# Run it when a change touches anything om generates for the engine: compose overrides, networks, policy laws, routes,
# egress, backup/restore, preview, rename, stop/start. Add a folder to testdata/e2e/realshapes/ for every new kind of compose file om must
# cope with. A shape om breaks is a bug in om, not in the shape: fix om, never the shape.
set -u
REPO=$(cd "$(dirname "$0")/../.." && pwd)
# OM_REAL_KEEP=1: on a failure leave the scratch core and workspace running, to look at them; OM_REAL_CLEANUP=<dir>
# (the directory it prints) then removes them and checks that your own core and units are unchanged.
if [ -n "${OM_REAL_CLEANUP:-}" ]; then W=$OM_REAL_CLEANUP; else W=$(mktemp -d "${TMPDIR:-/tmp}/om-real.XXXXXX"); fi
OM=$W/om; WS=$W/ws; FAIL=0; LOG=$W/log
for t in podman git curl script go; do command -v $t >/dev/null || { echo "need $t"; exit 2; }; done
[ "$(id -u)" != 0 ] || { echo "not as root"; exit 2; }
ok()  { echo "  PASS $*"; }
bad() { echo "  FAIL $*"; FAIL=1; [ "${OM_REAL_KEEP:-}" = 1 ] && exit 1; }  # with OM_REAL_KEEP=1 it stops at the first failure
live() { podman ps -a --no-trunc --format '{{.Names}} {{.ID}}' | grep '^om_' | sort; }
units() { sha256sum ~/.config/systemd/user/om-*.service ~/.config/systemd/user/om-*.timer 2>/dev/null; }
[ -n "${OM_REAL_CLEANUP:-}" ] || { live > $W/live-before; units > $W/units-before; }

export OM_CORE_PREFIX=tst OM_STATE_DIR=$W/state OM_CONFIG_DIR=$W/config
export OM_HTTP_PORT=18080 OM_HTTPS_PORT=18443 OM_PRIVATE_PORT_BASE=30000 OM_PUBLIC_PORT_BASE=30300 OM_STREAM_PORT_BASE=30600
export OM_GUEST_HTTP_PORT=18081 OM_GUEST_HTTPS_PORT=18444
mkdir -p $W/state $W/config $WS $W/shim
{ echo "export OM_CORE_PREFIX=tst OM_STATE_DIR=$W/state OM_CONFIG_DIR=$W/config OM_HTTP_PORT=18080 OM_HTTPS_PORT=18443"
  echo "export OM_PRIVATE_PORT_BASE=30000 OM_PUBLIC_PORT_BASE=30300 OM_STREAM_PORT_BASE=30600 OM_GUEST_HTTP_PORT=18081 OM_GUEST_HTTPS_PORT=18444"
  echo "OM=$W/om; WS=$W/ws"; } > $W/env.sh

cleanup() {
  if [ "${OM_REAL_KEEP:-}" = 1 ] && [ $FAIL != 0 ] && [ -z "${OM_REAL_CLEANUP:-}" ]; then
    echo "KEPT RUNNING for a look: $W   (source $W/env.sh; later: OM_REAL_CLEANUP=$W bash $0)"; exit 1
  fi
  echo "== clean up"
  (cd $WS 2>/dev/null && printf 'y\n' | timeout 300 script -qec "$OM deinit --yes" /dev/null >/dev/null 2>&1)
  for x in gi ng ud ue; do (cd $W/$x 2>/dev/null && printf 'y\n' | timeout 300 script -qec "$OM deinit --yes" /dev/null >/dev/null 2>&1); done
  $OM core stop >/dev/null 2>&1
  podman ps -a --format '{{.Names}}' | grep -E '^(tst|rt|rt2|gi|ng|ud|ud2|ue)[_-]' | xargs -r podman rm -f >/dev/null 2>&1
  podman network ls --format '{{.Name}}' | grep -E '^(tst|rt|rt2|gi|ng|ud|ud2|ue)[_-]' | xargs -r -n1 podman network rm -f >/dev/null 2>&1
  podman volume ls --format '{{.Name}}' | grep -E '^(tst|rt|rt2|gi|ng|ud|ud2|ue)[_-]' | xargs -r podman volume rm >/dev/null 2>&1
  left=$(podman ps -a --format '{{.Names}}' | grep -cE '^(tst|rt|rt2|gi|ng|ud|ud2|ue)[_-]'; podman network ls --format '{{.Name}}' | grep -cE '^(tst|rt|rt2|gi|ng|ud|ud2|ue)[_-]')
  [ "$(echo $left | tr -d ' ')" = "00" ] && ok "no scratch container or network left" || bad "scratch left behind: $left"
  [ "$(live)" = "$(cat $W/live-before)" ] && ok "your core's containers are unchanged" || bad "YOUR CORE CHANGED"
  [ "$(units)" = "$(cat $W/units-before)" ] && ok "your systemd units are unchanged" || bad "YOUR SYSTEMD UNITS CHANGED"
  [ $FAIL = 0 ] && { echo "REAL ENGINE CHECK: PASS"; rm -rf $W; } || echo "REAL ENGINE CHECK: FAIL (kept: $W)"
  exit $FAIL
}
trap cleanup EXIT
[ -z "${OM_REAL_CLEANUP:-}" ] || exit 0

# a podman that answers "done" and does nothing for `compose down` (FAULT=sdown), to see that om does not take its word
cat > $W/shim/podman <<'EOF'
#!/bin/sh
case "$FAULT" in sdown) case " $* " in *" compose "*" down "*) exit 0;; esac;; esac
exec /usr/bin/podman "$@"
EOF
chmod +x $W/shim/podman

# om in a terminal (the deploy gate asks), in the workspace; prints the output and RC=<exit code>
omt() { (cd $WS && printf 'y\ny\ny\ny\ny\ny\ny\ny\ny\ny\n' | timeout 900 script -qec "$OM $*; echo RC=\$?" /dev/null 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | tr -d '\r') | tee -a $LOG; }
rc() { omt "$@" | sed -n 's/^RC=//p' | tail -1; }
running() { podman ps --format '{{.Names}}' | grep -cE '^(rt|rt2)[_-]'; }
# a web folder may need a moment after "running" before its program listens, so each one gets four tries over about four
# seconds; the ten seconds that a stale router entry once cost are still caught
reach() { local ws=$1 n=0 bad="" t c; for d in $(ls $WS/services); do c=""
    for t in 1 2 3 4; do c=$(curl -s -m 3 --resolve $ws.$d.localhost:$PORT:127.0.0.1 http://$ws.$d.localhost:$PORT/ | head -c 2); [ "$c" = ok ] && break; sleep 1; done
    [ "$c" = ok ] && n=$((n+1)) || bad="$bad $d"; done; echo "$n:$bad"; }


# Two more kinds of folder: a git repository whose data is ignored by git (so only a backup keeps it), and a folder that
# is not a repository at all. In both, om backs the data up, leaves out a service marked om.backup=off and says so,
# restores, and (with no repository) refuses what needs git and says why. $1 = gi or ng.
bigdata_case() {
  local id=$1 dir=$W/$1 stamp man before after
  mkdir -p $dir/services/app/data $dir/services/cache
  if [ "$id" = gi ]; then (cd $dir && git init -q -b main . && git config user.email t@t && git config user.name t); fi
  cat > $dir/services/app/compose.yml <<EOC
services:
  app:
    container_name: \${WORKSPACE_ID:-$id}_app
    image: haproxy:3.0-alpine
    user: "0"
    entrypoint: ["sh","-c"]
    command: ["while true; do printf 'HTTP/1.1 200 OK\\\\r\\\\nContent-Length: 2\\\\r\\\\n\\\\r\\\\nok' | nc -l -p 8080; done"]
    volumes:
      - ./data:/data
    labels:
      - "workspace.id=\${WORKSPACE_ID:-$id}"
    networks:
      - default
networks:
  default:
    name: \${WORKSPACE_NET:-${id}_net}
    external: true
EOC
  cat > $dir/services/cache/compose.yml <<EOC
services:
  cache:
    container_name: \${WORKSPACE_ID:-$id}_cache
    image: haproxy:3.0-alpine
    user: "0"
    entrypoint: ["sh","-c"]
    command: ["while true; do printf 'HTTP/1.1 200 OK\\\\r\\\\nContent-Length: 2\\\\r\\\\n\\\\r\\\\nok' | nc -l -p 8080; done"]
    volumes:
      - rebuildable:/cache
    labels:
      - "workspace.id=\${WORKSPACE_ID:-$id}"
      - "om.backup=off"
    networks:
      - default
networks:
  default:
    name: \${WORKSPACE_NET:-${id}_net}
    external: true
volumes:
  rebuildable:
EOC
  head -c 3000000 /dev/urandom > $dir/services/app/data/big.bin; echo seed > $dir/services/app/data/seed.txt
  before=$(sha256sum < $dir/services/app/data/big.bin)
  if [ "$id" = gi ]; then echo "services/app/data/" > $dir/.gitignore; fi
  (cd $dir && $OM init $id >/dev/null 2>&1) && ok "$id: om init" || { bad "$id: om init"; return; }
  if [ "$id" = gi ]; then (cd $dir && echo "services/app/data/" >> .gitignore && git add -A >/dev/null && git commit -qm start); fi
  out=$(omw $dir start); echo "$out" | tail -3
  [ "$(podman ps --format '{{.Names}}' | grep -c "^${id}_")" -ge 2 ] && ok "$id: both services run" || bad "$id: start ($(podman ps --format '{{.Names}}' | grep "^${id}_" | tr '\n' ' '))"
  omw $dir backup >/dev/null; stamp=$(ls -1 $W/state/backups/$id 2>/dev/null | tail -1); man=$W/state/backups/$id/$stamp/manifest.json
  [ -n "$stamp" ] && ok "$id: backup $stamp" || { bad "$id: no backup"; return; }
  grep -q 'services/app/data' $man && ok "$id: the data folder is in the backup" || bad "$id: data folder missing from the backup"
  grep -q 'om.backup=off' $man && ok "$id: the service marked om.backup=off is listed as left out" || bad "$id: no mention of om.backup=off"
  grep -q 'rebuildable' $man && ! grep -q '"kind": "volume"' $man && ok "$id: its volume is not in the backup" || bad "$id: the rebuildable volume was backed up"
  echo changed > $dir/services/app/data/seed.txt; rm -f $dir/services/app/data/big.bin
  omw $dir restore --yes $stamp >/dev/null
  after=$(sha256sum < $dir/services/app/data/big.bin 2>/dev/null)
  [ "$(cat $dir/services/app/data/seed.txt)" = seed ] && [ "$before" = "$after" ] && ok "$id: restore brings back the small and the large file" || bad "$id: restore ($after)"
  if [ "$id" = ng ]; then
    o=$(omw $dir sync); echo "$o" | grep -q 'not a git repository' && ok "ng: sync refuses and says why" || bad "ng: sync said: $(echo "$o" | tail -2)"
    o=$(omw $dir preview feat); echo "$o" | grep -q 'git repository' && ok "ng: preview refuses and says why" || bad "ng: preview said: $(echo "$o" | tail -2)"
    o=$(omw $dir status); echo "$o" | grep -qi 'local-only\|not a git' && ok "ng: status shows it as local-only" || bad "ng: status does not say local-only"
  fi
  [ "$(rc_in $dir stop)" = 0 ] && [ "$(podman ps --format '{{.Names}}' | grep -c "^${id}_")" = 0 ] && ok "$id: stop" || bad "$id: stop"
}
omw() { local d=$1; shift; (cd $d && printf 'y\ny\ny\ny\ny\ny\ny\ny\n' | timeout 900 script -qec "$OM $*; echo RC=\$?" /dev/null 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | tr -d '\r') | tee -a $LOG; }
rc_in() { local d=$1; shift; omw $d "$@" | sed -n 's/^RC=//p' | tail -1; }

# The UDP tier (ADR 0012), on the real engine: a service that echoes TCP and UDP on one number, a slot, a range on a
# fixed range, a datagram through the edge and the router, a second workspace asking for a taken port (refused, the owner
# named), the link network and the router's reach, and nothing left after stop and deinit. Ports come from the
# scratch block; 31000-31001 are the fixed ones.
udp_case() {
  local dir=$W/ud dir2=$W/ue got o lan pp
  mkdir -p $dir/services/echo $dir/services/lst $dir/services/pub $dir2/services/clash
  cat > $dir/services/pub/compose.yml <<EOC
services:
  pub:
    container_name: \${WORKSPACE_ID:-ud}_pub
    image: haproxy:3.0-alpine
    user: "0"
    entrypoint: ["sh","-c"]
    command: ["while true; do nc -u -l -p 9300 -e cat; done"]
    labels:
      - "workspace.id=\${WORKSPACE_ID:-ud}"
      - "om.udp=9300"
      - "dashboard.scope=public"
    networks:
      - default
networks:
  default:
    name: \${WORKSPACE_NET:-ud_net}
    external: true
EOC
  cat > $dir/services/echo/compose.yml <<EOC
services:
  echo:
    container_name: \${WORKSPACE_ID:-ud}_echo
    image: haproxy:3.0-alpine
    user: "0"
    entrypoint: ["sh","-c"]
    command: ["(while true; do nc -l -p 9000 -e cat; done) & (while true; do nc -u -l -p 9000 -e cat; done) & (while true; do nc -u -l -p 9100 -e cat; done) & (while true; do nc -u -l -p 9101 -e cat; done) & exec sleep 100000"]
    labels:
      - "workspace.id=\${WORKSPACE_ID:-ud}"
      - "om.udp=9000:31000,9100-9101:31001-31002"
      - "om.tcp=9000"
      - "om.tcp.port=31000"
    networks:
      - default
networks:
  default:
    name: \${WORKSPACE_NET:-ud_net}
    external: true
EOC
  cat > $dir/services/lst/compose.yml <<EOC
services:
  lst:
    container_name: \${WORKSPACE_ID:-ud}_lst
    image: haproxy:3.0-alpine
    user: "0"
    entrypoint: ["sh","-c"]
    command: ["(while true; do nc -l -p 9200 -e cat; done) & (while true; do nc -l -p 9201 -e cat; done) & exec sleep 100000"]
    labels:
      - "workspace.id=\${WORKSPACE_ID:-ud}"
      - "om.tcp=9200-9201:31010-31011"
    networks:
      - default
networks:
  default:
    name: \${WORKSPACE_NET:-ud_net}
    external: true
EOC
  cat > $dir2/services/clash/compose.yml <<EOC
services:
  clash:
    container_name: \${WORKSPACE_ID:-ue}_clash
    image: haproxy:3.0-alpine
    user: "0"
    entrypoint: ["sh","-c"]
    command: ["exec sleep 100000"]
    labels:
      - "workspace.id=\${WORKSPACE_ID:-ue}"
      - "om.udp=9000:31000"
    networks:
      - default
networks:
  default:
    name: \${WORKSPACE_NET:-ue_net}
    external: true
EOC
  (cd $dir && $OM init ud >/dev/null 2>&1 && git init -q -b main . && git config user.email t@t && git config user.name t && git add -A >/dev/null && git commit -qm udp) && ok "ud: om init" || { bad "ud: om init"; return; }
  (cd $dir2 && $OM init ue >/dev/null 2>&1) || { bad "ue: om init"; return; }
  [ "$(podman network inspect tst_udp_link --format '{{range .Subnets}}{{.Subnet}}{{end}}' 2>/dev/null | grep -c '^10\.254\.')" = 1 ] && ok "the UDP link network exists on a subnet of its own" || bad "no UDP link network: $(podman network ls --format '{{.Name}}' | grep tst_ | tr '\n' ' ')"
  [ "$(podman network inspect tst_udp_link --format '{{.Internal}}' 2>/dev/null)" = true ] && ok "the UDP link is internal" || bad "the UDP link is not internal"
  o=$(omw $dir start); echo "$o" | tail -3
  echo "$o" | grep -q 'Not every TCP or UDP port of the services is published yet.*om core restart' && ok "ud: start says the edge needs a restart for the fixed ports" || bad "ud: no word about restarting the core"
  $OM core restart >$W/core2.log 2>&1 && ok "core restart publishes the fixed ports" || bad "core restart: $(tail -2 $W/core2.log)"
  podman port tst_udp_edge 2>/dev/null | grep -q '31002/udp' && ok "the UDP edge publishes 31000-31002" || bad "the UDP edge does not publish 31002/udp"
  [ "$(podman ps --format '{{.Names}}' | grep -c '^ud_')" = 3 ] && ok "ud: all three services run" || bad "ud: start ($(podman ps --format '{{.Names}}' | grep '^ud_' | tr '\n' ' '))"
  sleep 3
  for p in 31010 31011; do
    got=$(printf "tcp$p" | timeout 4 nc -w 2 127.0.0.1 $p 2>/dev/null | head -c 8)
    [ "$got" = "tcp$p" ] && ok "a TCP list: $p answers through the stream edge and router" || bad "TCP $p (a list) does not answer (got: '$got')"
  done
  [ "$(ls $W/state/stream/fragments/router | grep -c '^ud\.lst')" = 2 ] && ok "ud: one router fragment per port of the list" || bad "ud: fragments: $(ls $W/state/stream/fragments/router | tr '\n' ' ')"
  lan=$(sed -n 's/^LAN_IP=//p' $W/state/runtime.env); pp=$(sed -n 's/^route [0-9.]*:\([0-9]*\) ud_pub:9300$/\1/p' $W/state/stream/udp-router/udp.conf)
  [ -z "$(podman port tst_stream_edge 2>/dev/null | grep -vE '127\.0\.0\.1|::1')" ] && ok "no private TCP port is bound on the LAN" || bad "TCP bound off loopback: $(podman port tst_stream_edge | grep -vE '127\.0\.0\.1|::1' | head -3)"
  case "$lan" in ""|*.invalid) echo "  (no LAN address: the public-port-on-the-LAN check is skipped)";;
  *) [ -n "$pp" ] && [ "$(podman port tst_udp_edge 2>/dev/null | grep -vE '127\.0\.0\.1|::1' | sed 's/.* -> //')" = "$lan:$pp" ] && ok "of the UDP ports only the public service's is bound on the LAN" || bad "UDP on the LAN: want $lan:$pp, got: $(podman port tst_udp_edge | grep -vE '127\.0\.0\.1|::1' | head -3)";;
  esac
  [ "$(cat $W/state/stream/udp-router/udp.conf 2>/dev/null | grep -c '^route .*ud_echo:')" = 3 ] && ok "ud: three UDP routes in the router's config" || bad "ud: router config: $(grep -v '^#' $W/state/stream/udp-router/udp.conf 2>/dev/null | tr '\n' ';')"
  podman network inspect ud_net --format '{{range .Containers}}{{.Name}} {{end}}' 2>/dev/null | grep -q tst_udp_router && ok "the UDP router is on the workspace network" || bad "the UDP router is not on ud_net"
  sleep 3
  for p in 31000 31001 31002; do
    got=$(exec 3<>/dev/udp/127.0.0.1/$p 2>/dev/null && { echo "ping$p" >&3; timeout 4 head -c 9 <&3; } 2>/dev/null)
    [ "$got" = "ping$p" ] && ok "a datagram to $p/udp comes back through the edge and the router" || bad "no answer on $p/udp (got: '$got')"
  done
  got=$(printf 'tcp31000' | timeout 4 nc -w 2 127.0.0.1 31000 2>/dev/null | head -c 8)
  [ "$got" = tcp31000 ] && ok "TCP and UDP share the number 31000" || bad "TCP on 31000 does not answer (got: '$got')"
  # the router listens only on the link, and a workspace container reaches neither UDP container
  podman run --rm --network ud_net --read-only --cap-drop ALL -v $W/state/bin:/om:ro,z $(podman inspect tst_udp_router --format "{{.ImageName}}") /om/om-dashboard probe udp tst_udp_edge:31000 tst_udp_router:31000 2>/dev/null | grep -qE '^(refused|unreachable) (refused|unreachable)$' \
    && ok "from the workspace network neither UDP container answers" || bad "a UDP container answered a workspace container"
  o=$(omw $dir2 start); echo "$o" | grep -q 'UDP port 31000 is already reserved by ud/echo' && ok "ue: a taken port is refused and the owner is named" || bad "ue: said: $(echo "$o" | grep -i udp | head -2)"
  [ "$(rc_in $dir stop)" = 0 ] && ok "ud: stop" || bad "ud: stop"
  got=$(exec 3<>/dev/udp/127.0.0.1/31000 2>/dev/null && { echo x >&3; timeout 2 head -c 1 <&3; } 2>/dev/null)
  [ -z "$got" ] && ok "after stop the datagram port answers nothing" || bad "a stopped service still answers ($got)"
  [ "$(rc_in $dir start)" = 0 ] && sleep 3 && got=$(exec 3<>/dev/udp/127.0.0.1/31001 2>/dev/null && { echo again >&3; timeout 4 head -c 5 <&3; } 2>/dev/null)
  [ "$got" = again ] && ok "ud: after stop and start the datagram goes through again" || bad "ud: after a restart no answer (got: '$got')"
  (cd $dir && printf 'ud2\ny\ny\ny\ny\n' | timeout 900 script -qec "$OM rename ud2" /dev/null >>$LOG 2>&1)
  sleep 5
  got=$(exec 3<>/dev/udp/127.0.0.1/31001 2>/dev/null && { echo moved >&3; timeout 4 head -c 5 <&3; } 2>/dev/null)
  [ "$got" = moved ] && ok "ud2: after a rename the datagram port is the same and answers" || bad "ud2: after a rename no answer on 31001/udp (got: '$got')"
  ! grep -q ' ud_echo:' $W/state/stream/udp-router/udp.conf && ! grep -q '"ud/' $W/state/registry/udp_ports.json $W/state/registry/stream_ports.json && ok "ud2: nothing is left under the old name" || bad "ud2: routes or ports left under the old name"
  (cd $dir && printf 'y\n' | timeout 300 script -qec "$OM deinit --yes" /dev/null >/dev/null 2>&1)
  [ -z "$(grep -v '^#' $W/state/stream/udp-router/udp.conf 2>/dev/null | grep -E 'ud2?_echo')" ] && [ "$(podman ps -a --format '{{.Names}}' | grep -cE '^ud2?_')" = 0 ] && [ "$(ls $W/state/stream/fragments/router $W/state/stream/fragments/edge | grep -cE '^ud2?\.')" = 0 ] && ok "ud: deinit leaves no route and no container" || bad "ud: deinit left something"
  grep -qE '"ud2?/' $W/state/registry/udp_ports.json 2>/dev/null && bad "ud: deinit left its datagram ports in the registry" || ok "ud: its ports are released"
}

echo "== build (static: the dashboard container runs a copy of it)"
(cd $REPO && CGO_ENABLED=0 go build -o $OM ./cmd/om) || { bad "build"; exit 1; }
echo "== second core ($OM_CORE_PREFIX)"
(cd $WS && git init -q -b main . && git config user.email t@t && git config user.name t)
$OM core start >$W/core.log 2>&1 && ok "core start" || { bad "core start: $(tail -3 $W/core.log)"; exit 1; }
[ "$(podman ps --format '{{.Names}}' | grep -c '^tst_')" = 9 ] && ok "nine core containers" || bad "core containers"
if [ "${OM_REAL_ONLY:-}" = bigdata ]; then bigdata_case gi; bigdata_case ng; exit $FAIL; fi
if [ "${OM_REAL_ONLY:-}" = udp ]; then udp_case; exit $FAIL; fi

echo "== the workspace: one folder with three services (a build, a volume, a dependency), a worker, 24 shapes"
(cd $WS && $OM init rt >/dev/null 2>&1) || { bad "init"; exit 1; }
# the shapes are plain files (testdata/e2e/realshapes/<folder>/): every service name is unique in the workspace, since
# the folders share one compose project; a folder's name says what it covers (readonly, nonroot, egresslearn, anchors, ...)
mkdir -p /tmp/om-shape-host && \cp -rf "$REPO/testdata/e2e/realshapes/." "$WS/services/" || { bad "shapes"; exit 1; }
(cd $WS && git add -A >/dev/null && git commit -qm shapes)

echo "== start"
out=$(omt start); echo "$out" | tail -4
PORT=$(echo "$out" | sed -n 's/.*Access via: http:\/\/[^:]*:\([0-9]*\).*/\1/p' | tail -1); : ${PORT:=8082}
[ "$(running)" = 29 ] && ok "29 containers running (the init job exited, as it should)" || bad "running: $(running), expected 29: $(podman ps -a --format '{{.Names}} {{.Status}}' | grep -E '^rt' | grep -v 'Up ' | tr '\n' ';')"
echo "$out" | grep -q 'no service is named rt_nocname' && ok "om says nocname cannot be reached" || bad "no warning for nocname"
r=$(reach rt); [ "${r%%:*}" = 23 ] && ok "23 folders answer through the edge (not: ${r#*:})" || bad "reachable: $r (expected 23; nocname noport worker are not web pages)"

echo "== stop, start, start again, restart"
[ "$(rc stop)" = 0 ] && [ "$(running)" = 0 ] && ok "stop: nothing runs" || bad "stop (running: $(running))"
[ "$(rc start)" = 0 ] && [ "$(running)" = 29 ] && ok "start" || bad "start (running: $(running))"
[ "$(rc start)" = 0 ] && [ "$(running)" = 29 ] && ok "start again changes nothing" || bad "second start (running: $(running))"
# a service with a fixed egress address comes back as the same host: without a fixed hardware address too, the router's
# old table entry kept the edge from reaching it for ten seconds after every start (found on a real engine)
rc stop >/dev/null; rc start >/dev/null; r=$(reach rt)
[ "${r%%:*}" = 23 ] && ok "after a stop and start every web folder answers at once" || bad "slow to answer after a start: $r (expected 23 at once)"
[ "$(rc restart --build)" = 0 ] && [ "$(running)" = 29 ] && ok "restart --build" || bad "restart --build (running: $(running))"

echo "== stored facts that no longer match the engine are replaced, not trusted"
rc stop >/dev/null
# an address of a subnet the engine no longer has (found on a real workspace), and unreadable records
echo '{"namedvol": "10.89.67.50", "twosvc": "10.89.67.51"}' > "$W/state/egress/ips/rt.json"
echo "not json" > "$W/state/networks/egress.json"
echo "{" > "$W/state/registry/service_ports.json"
[ "$(rc start)" = 0 ] && [ "$(running)" = 29 ] && ok "start with a stale egress address and unreadable records: all 29 run" || bad "stale stored facts (running: $(running))"
r=$(reach rt); [ "${r%%:*}" = 23 ] && ok "23 folders answer again" || bad "reachable after stale facts: $r"

echo "== backup, change, restore, restore again"
omt backup >/dev/null; STAMP=$(ls -1 $W/state/backups/rt | tail -1)
[ -n "$STAMP" ] && ok "backup $STAMP" || bad "no backup"
echo changed > $WS/services/web/data/seed.txt
[ "$(rc restore --yes $STAMP)" = 0 ] && [ "$(cat $WS/services/web/data/seed.txt)" = seed ] && ok "restore puts the data back" || bad "restore"
[ "$(rc restore --yes $STAMP)" = 0 ] && [ "$(cat $WS/services/web/data/seed.txt)" = seed ] && [ "$(running)" = 29 ] && ok "restore again changes nothing" || bad "second restore"

echo "== preview, preview rm (no network is left behind)"
# the preview runs three folders only: a second copy of all 26 shapes would double the containers and the memory
(cd $WS && git checkout -q -b feat && for d in $(ls services | grep -vxE 'web|worker|namedvol'); do touch services/$d/.omignore; done \
  && git add -A >/dev/null && git commit -qm "preview of three folders" && git checkout -q main)
omt preview feat >/dev/null
pn=$(podman network ls --format '{{.Name}}' | grep -c '^rt--'); [ "$pn" -gt 0 ] && ok "the preview has its networks ($pn)" || bad "preview did not start"
[ "$(rc preview rm feat)" = 0 ] && ok "preview rm" || bad "preview rm"
left=$(podman network ls --format '{{.Name}}' | grep -c '^rt--'); c=$(podman ps -a --format '{{.Names}}' | grep -c '^rt--')
[ "$left" = 0 ] && [ "$c" = 0 ] && ok "no preview network or container left" || bad "preview left $left networks, $c containers"

echo "== a stop the engine only pretends to do is not taken at its word"
o=$(cd $WS && FAULT=sdown PATH=$W/shim:$PATH printf 'y\n' | FAULT=sdown PATH=$W/shim:$PATH timeout 300 script -qec "$OM stop; echo RC=\$?" /dev/null 2>&1 | sed 's/\x1b\[[0-9;]*m//g')
echo "$o" | grep -q 'was not stopped: the engine said it was' && echo "$o" | grep -q 'RC=1' && [ "$(running)" = 29 ] && ok "stop with a silent engine: exit 1, says what still runs, nothing lost" || bad "silent stop: $(echo "$o" | tail -3)"
[ "$(rc stop)" = 0 ] && [ "$(running)" = 0 ] && ok "stop (engine honest again)" || bad "stop afterwards"
[ "$(rc start)" = 0 ] && [ "$(running)" = 29 ] && ok "start afterwards" || bad "start afterwards"

echo "== rename (the new name is typed)"
(cd $WS && printf 'rt2\ny\ny\ny\n' | timeout 900 script -qec "$OM rename rt2" /dev/null >>$LOG 2>&1)
[ "$(podman ps --format '{{.Names}}' | grep -c '^rt2_')" = 27 ] && ok "27 containers under the new name" || bad "rename: rt2_ $(podman ps --format '{{.Names}}' | grep -c '^rt2_'), rt_ $(podman ps --format '{{.Names}}' | grep -c '^rt_')"
r=$(reach rt2); [ "${r%%:*}" = 23 ] && ok "23 folders answer under rt2" || bad "reachable under rt2: $r"

echo "== a git repository whose data git does not keep, and a folder that is not a repository"
bigdata_case gi
bigdata_case ng

echo "== the UDP tier (ADR 0012)"
udp_case
