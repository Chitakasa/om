# ADR 0012 — UDP and port lists: the datagram relay, one label shape for TCP and UDP

- **Status:** accepted (2026-12-15; built; the fake-engine proof and the real-engine run passed 2026-12-15; `om.tcp` takes the same spec)
- **Date:** 2026-12-15
- **Relates to:** ADR 0005 (the raw TCP stream tier), ADR 0011 (the proof)

## Context

om reaches a service over HTTP (Caddy) or over one TCP port (`om.tcp`, ADR 0005). A workload that speaks UDP, or
needs several ports (remote desktop, streamed sessions, voice and video, DNS or VPN endpoints, QUIC), cannot be
reached, and the `ports` law stops a compose file from publishing host ports itself. HAProxy, the TCP tier's engine,
cannot proxy UDP, and om has no daemon of its own, so the relay is a core container.

## Measurement (2026-12-15, rootless Podman 6.2.1 on Linux, nginx 1.28-alpine, throwaway containers)

Setup: a UDP echo service on a private network, nginx `stream` with `listen <port> udp; proxy_pass echo:9000;
proxy_timeout 20s; proxy_responses 1;`, published on `127.0.0.1`; the container was read-only, `cap_drop: ALL`
(+ `NET_BIND_SERVICE`, `SETUID`, `SETGID`), 128 MB. 2000 datagrams of 1200 bytes, one at a time.

| Path | lost | p50 | p99 | max |
|---|---|---|---|---|
| client container to the echo service, same network | 0 | 16 µs | 151 µs | 1.9 ms |
| host loopback through the published port and nginx | 0 | 76 µs | 1.3 ms | 5.4 ms |

- Memory 2.6 MB, 2 processes. A restart of the relay: the next datagram was answered, none lost (20 of 20).
- Idle: after 25 s of silence (past `proxy_timeout`) the same client socket was answered again, because nginx opens a
  new session on the next datagram. A service that needs the **same upstream source port** across a longer silence
  must send keepalives, or set a longer `proxy_timeout`; the default must be stated in the docs.
- Not measured, and so not decided here: the client address the service sees (rootless port forwarding hides the
  real one, as it does for TCP; the edge's `X-Om-*` mechanism does not exist for UDP), throughput near line rate, and
  behaviour with a VPN client in the loop (the owner's device).

## Decision

1. **Engine: a relay built into om** (`om udp-relay run|check <config>`, `internal/udprelay`), run in the pinned Alpine
   image with the om binary mounted at `/om`, as the dashboard and the probes are. nginx `stream` (measured above) was
   tried first and dropped: its config names every target container, so one stopped service fails `nginx -t` and the
   reload for every workspace's UDP, and nginx 1.28 cannot resolve names per session (`resolver local=on` is newer).
   The relay looks a name up when a session opens, keeps one socket per client address (idle 60 s, at most 1024 per
   route, datagrams over 16 KB dropped), re-reads its config when the file changes and keeps the last good one when a
   new one does not parse, and logs no content. In a unit test it adds about 5 µs at p50 over a direct echo (13 µs
   against 8 µs) (the 76 µs measured through nginx is mostly the engine's own forwarding).
2. **Two containers, as the TCP tier has two.** `om_udp_edge` publishes the datagram ports and sits on `om_core_net` and
   on `om_udp_link`. `om_udp_router` sits on the link and on every workspace network and listens **only** on its link
   address. The TCP tier joins them with Unix sockets, which cannot carry datagrams, so the link is a network of its
   own (internal, a fixed /29: `10.254.250.0/29` for the first core, `10.254.N.0/29` with N from 1 to 249 derived from
   the prefix for a second core, passed in `runtime.env`), with fixed addresses because each relay needs the other's
   address before any name resolves. The router admits only the edge's address (`allow`). No workspace container is
   on the link, and `om doctor` probes from each workspace network that neither container answers a datagram or
   listens silently (*UDP isolation*).
3. **One label shape for TCP and UDP**, strict and fail closed like `om.tcp`:
   - `om.udp=<spec>` and `om.tcp=<spec>`, where a spec is a comma list of items: `P` (container port P, a host port
     from the block), `P:H` (container port P on host port H), `A-B` (a range, host ports from the block, the same
     number count) or `A-B:C-D` (a range on a range, equal length). At most 64 ports per service; a port outside
     1-65535, a repeated one, or a range that runs backwards is an error.
   - `om.tcp.port` stays working as before (one fixed host port). The same number on TCP and UDP is two labels with
     the same `H`, and is allowed: they are different protocols.
   - Scope (`dashboard.scope=public`) and logging (`om.log=off`) apply to both protocols, as today.
4. **Allocation** is from a block of 200 at `OM_UDP_PORT_BASE` (default 22200, because 23000 and up is where a second account's blocks start; validated with the other three
   blocks: inside 1024-65535, not overlapping, not holding a front-door port). A fixed host port outside the block
   that is free is allowed; one taken by another workspace is refused and the owner is named (as for TCP). Records
   live in `<state>/registry/udp_ports.json`.
5. **Previews** get slots from the block and refuse fixed host numbers (two checkouts of one branch would collide),
   and say so.
6. **Firewall**, in step with the TCP tier's split. While no service has datagram ports nothing is opened. Otherwise the
   default block is open on the VPN addresses (and loopback, always), a fixed port the same, and a `public` service's
   ports are open on every address, one by one; the block is open as a whole (not port by port) because a port without a
   service has no listener, as for TCP. `om.net` and `OM_VPN_ALLOW` apply to the datagram ports like the TCP ones
   (`Policy["udp"]`); a service whose address rules the applied firewall lacks gets no route (fail closed); first
   packets are logged as `om-in` except for `om.log=off` services. `om doctor` lists *UDP firewall* and *UDP isolation*
   only while the tier is in use. The relay cannot filter per source: rootless port forwarding hides the client's
   address, and a datagram has no login. The `ports` law, the host-network refusal and the rule that om touches the host
   only in opt-in commands do not change.
7. **Out of scope, said in the docs:** multicast, broadcast, LAN discovery, SCTP and ICMP cannot cross a proxy or a
   VPN; the client types the address `om status` prints.

## Consequences

- Two more core containers (limits and a health check like the others: `mem_limit 128m`, `pids_limit 128`,
  `om udp-relay check` as the check). The core's container list grows from seven to nine, so the hand-edited goldens listed in `CLAUDE.md`
  (`core.json`, `engine.log.golden`, the seven `container inspect` calls after `core stop`) change by hand, and the
  change is listed there.
- The proof gains the datagram commands in `proofClass` and ADR 0011's table, and `realengine.sh` gains shapes that
  send and receive a datagram, use TCP and UDP on one number, a range and a fixed port, collide two workspaces, run
  as a preview, and leave nothing behind after stop, down, rename and deinit.
- Open until a real run: the router-to-edge isolation in (2); what source address the service sees; the VPN case.
