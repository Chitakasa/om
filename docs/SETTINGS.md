<!-- Generated from the code (internal/cli/refdocs.go): do not edit. Run `go test ./internal/cli -run TestReferenceDocs -update` after a change. -->
# Settings

Machine settings live in `~/.config/om/om.env` (`$OM_CONFIG_DIR/om.env`), one `KEY=value` per line, written readable by you only. Read and change them with `om config show`, `om config set KEY=value` and `om config unset KEY`: every value is checked, and `OM_NOTIFY_URL` is shown as `***` unless you ask. `auto` means "detect it"; `off` means "switch it off". Most changes take effect after the command named under *Then run*.

## `OM_ACME_CA`

The certificate authority for `om.domain` sites. `default` is Let's Encrypt; `staging` is Let's Encrypt's test CA (certificates no browser trusts, generous limits: use it for a first trial); a URL is any other ACME directory. Takes effect on the next route sync (`om public enable`, which also refreshes when it is already on).

- **Default:** `default`
- **Accepts:** `default`, `staging` or an https:// URL
- **Change it with:** `om config set OM_ACME_CA=<value>`
- **Then run:** `om public enable`

## `OM_ACME_EMAIL`

The contact address given to the certificate authority for `om.domain` sites (expiry notices). Empty: none.

- **Default:** (empty)
- **Accepts:** an address, or empty
- **Change it with:** `om config set OM_ACME_EMAIL=<value>`
- **Then run:** `om public enable`

## `OM_BACKUP_DIR`

Where `om backup` writes, one folder per workspace and per backup. `auto`: `backups/` in om's state folder. Backups hold your services' data: keep the folder private, and copy it off this machine with the tool you use for that (borg, restic, rclone).

- **Default:** `auto`
- **Accepts:** `auto` or an absolute path
- **Change it with:** `om config set OM_BACKUP_DIR=<value>`

## `OM_BACKUP_KEEP`

How many backups `om backup` keeps per workspace; older ones are removed after a new one is written. `--keep` overrides it.

- **Default:** `7`
- **Accepts:** 1-365, default 7
- **Change it with:** `om config set OM_BACKUP_KEEP=<value>`

## `OM_DOMAINS`

Serves the `om.domain` names of services on the internet over HTTPS (automatic Let's Encrypt certificates, public view only). `off` (default): no domain is served and every domain route is removed. See docs/adr/0007-public-domains.md.

- **Default:** `off`
- **Accepts:** `off` or `on`
- **Change it with:** `om config set OM_DOMAINS=<value>`
- **Then run:** `om core reload`

## `OM_FIREWALL_EXTRA_TCP`

Extra inbound TCP ports the host firewall lets through, for example `1714-1764`.

- **Default:** (empty)
- **Accepts:** a comma list of ports or ranges
- **Change it with:** `om config set OM_FIREWALL_EXTRA_TCP=<value>`
- **Then run:** `om firewall apply`

## `OM_FIREWALL_EXTRA_UDP`

Extra inbound UDP ports the host firewall lets through.

- **Default:** (empty)
- **Accepts:** a comma list of ports or ranges
- **Change it with:** `om config set OM_FIREWALL_EXTRA_UDP=<value>`
- **Then run:** `om firewall apply`

## `OM_GUEST_HTTPS_PORT`

The same for HTTPS. See `OM_GUEST_HTTP_PORT`.

- **Default:** (empty)
- **Accepts:** 1024-65535, default 8443
- **Change it with:** `om config set OM_GUEST_HTTPS_PORT=<value>`
- **Then run:** `om core restart, then om firewall apply`

## `OM_GUEST_HTTP_PORT`

The host port on a trusted VPN address that serves only the public tier (HTTP), for VPN guests. Move it when another user's om or server holds it.

- **Default:** (empty)
- **Accepts:** 1024-65535, default 8080
- **Change it with:** `om config set OM_GUEST_HTTP_PORT=<value>`
- **Then run:** `om core restart, then om firewall apply`

## `OM_HTTPS_PORT`

The host port of the front door (HTTPS). `auto`: 443 if free, else the first free one of 8444, 9443 and 9444, remembered like `OM_HTTP_PORT`.

- **Default:** `443`
- **Accepts:** 1-65535, or `auto`
- **Change it with:** `om config set OM_HTTPS_PORT=<value>`
- **Then run:** `om core restart, then om firewall apply`

## `OM_HTTP_PORT`

The host port of the front door (HTTP). `auto`: `om core start` takes 80 if this machine can bind it, else the first free one of 8000, 8888 and 9080, and remembers it, so URLs do not change between starts. Set a number to pin it, for example to run a second om, for another OS user, on the same machine.

- **Default:** `80`
- **Accepts:** 1-65535, or `auto`
- **Change it with:** `om config set OM_HTTP_PORT=<value>`
- **Then run:** `om core restart, then om firewall apply`

## `OM_LAN_IP`

The address om treats as this machine's LAN address, where the public tier is served. `auto` detects it; `off` turns the LAN tier off.

- **Default:** `auto`
- **Accepts:** `auto`, `off`, or an IPv4 address
- **Change it with:** `om config set OM_LAN_IP=<value>`
- **Then run:** `om core restart`

## `OM_MACHINES`

Your other machines, by name, for `om ui --ssh <name>` and the control panel's Machines list (it opens their panel through SSH: key-based login, nothing listens on their network). Up to 20; a name is lowercase letters, digits and -.

- **Default:** (empty)
- **Accepts:** `name=[user@]host,…`, or empty
- **Change it with:** `om config set OM_MACHINES=<value>`

## `OM_NOTIFY`

Where om sends messages about updates and failures. `auto` is desktop toasts only, so nothing leaves the machine; `webhook` posts to `OM_NOTIFY_URL` and is never automatic. Every message is also written to `notify.log`.

- **Default:** `auto`
- **Accepts:** `auto`, `off`, or a comma list of `desktop`, `webhook`
- **Change it with:** `om config set OM_NOTIFY=<value>`

## `OM_NOTIFY_URL`

Where the webhook channel posts, for example an ntfy topic. It acts like a password: the file is kept 0600 and `om config` shows it as `***`.

- **Default:** (empty)
- **Accepts:** an `https://` URL (`http://` only to this machine or a private address)
- **Change it with:** `om config set OM_NOTIFY_URL=<value>`

## `OM_POLICY`

The deploy policy gate: privileged containers, host namespaces, `ports:`, engine sockets and sensitive mounts. `enforce` refuses the compose file and names the fix; `warn` only reports. See `om policy check`.

- **Default:** `enforce`
- **Accepts:** `enforce` or `warn`
- **Change it with:** `om config set OM_POLICY=<value>`

## `OM_PRIVATE_PORT_BASE`

The first port of the block of 200 that gives each private web service its own port (and so its own browser origin). Move it when those ports are taken. Together with `OM_PUBLIC_PORT_BASE` and `OM_STREAM_PORT_BASE` the three blocks must not overlap or contain a front-door port; otherwise all three fall back to their defaults and `om doctor` says so. Restart the core after changing it (`om core restart`).

- **Default:** (empty)
- **Accepts:** 1024-65335, default 20000
- **Change it with:** `om config set OM_PRIVATE_PORT_BASE=<value>`
- **Then run:** `om core restart, then om firewall apply`

## `OM_PUBLIC_PORT_BASE`

The first port of the block of 200 that serves public web services on the LAN and VPN addresses. See `OM_PRIVATE_PORT_BASE`.

- **Default:** (empty)
- **Accepts:** 1024-65335, default 21000
- **Change it with:** `om config set OM_PUBLIC_PORT_BASE=<value>`
- **Then run:** `om core restart, then om firewall apply`

## `OM_SIGNED`

Signed deploys: a clean commit must be signed by a key in the workspace's `.om/allowed_signers`. `auto` enforces as soon as git is set up to sign with an SSH key, and warns otherwise. A dirty tree always runs as an unsigned dev generation.

- **Default:** `auto`
- **Accepts:** `auto`, `warn` or `enforce`
- **Change it with:** `om config set OM_SIGNED=<value>`

## `OM_STREAM_PORT_BASE`

The first port of the block of 200 that raw TCP stream services (`om.tcp`) get unless they ask for a port. See `OM_PRIVATE_PORT_BASE`.

- **Default:** (empty)
- **Accepts:** 1024-65335, default 22000
- **Change it with:** `om config set OM_STREAM_PORT_BASE=<value>`
- **Then run:** `om core restart, then om firewall apply`

## `OM_TRUSTED_USERS`

Other accounts on this machine that are yours. `om doctor` does not count them as people who could use the private tier without a login.

- **Default:** (empty)
- **Accepts:** a comma list of account names
- **Change it with:** `om config set OM_TRUSTED_USERS=<value>`

## `OM_UDP_PORT_BASE`

The first port of the block of 200 that datagram services (`om.udp`) get unless they ask for a port. It must not overlap the other three blocks or hold a front-door port; otherwise the default is used and `om doctor` says so. See `OM_PRIVATE_PORT_BASE`.

- **Default:** (empty)
- **Accepts:** 1024-65335, default 22200
- **Change it with:** `om config set OM_UDP_PORT_BASE=<value>`
- **Then run:** `om core restart, then om firewall apply`

## `OM_UPDATE_CHECK`

Whether om looks for a newer release. `on`: at most once a day, in a terminal command (two seconds at most) or in the scheduled self-heal, om asks GitHub for the newest release number: nothing about you or your machine is sent but what any web request carries. A newer one (or the same number published again with a different binary) shows as a line after the command and as one desktop notification. `off`: om never asks; `om upgrade` still works. The environment variable of the same name wins over the setting (for a CI job or a container).

- **Default:** (empty)
- **Accepts:** `on` (default) or `off`
- **Change it with:** `om config set OM_UPDATE_CHECK=<value>`

## `OM_VPN`

The VPNs trusted to reach the private tier: only VPNs whose members are all your own devices. None by default. Set it with `om vpn trust <interface>`.

- **Default:** (empty)
- **Accepts:** `auto`, or interfaces / addresses such as `wg0,10.8.0.1`
- **Change it with:** `om vpn trust|untrust <interface>` (it also updates the firewall)

## `OM_VPN_ALLOW`

Only these VPN devices reach the private tier; other devices on a trusted VPN get the public tier. Empty means every device on a trusted VPN. Set it with `om vpn allow <device>`; the host firewall enforces it (`om firewall apply`), and until it does the VPN's private tier stays closed.

- **Default:** (empty)
- **Accepts:** empty, or addresses and ranges
- **Change it with:** `om vpn allow|disallow <device>` (it also updates the firewall)

## `OM_WALLPAPERS_DIR`

The folder the dashboard takes wallpapers from, with its subfolders. `auto` uses `~/Pictures` when it exists, else a folder in om's data. Whoever can open the dashboard (this machine, trusted VPN devices) can browse the folders and pictures below it, so `/`, your home folder (or one holding it) and hidden folders are refused.

- **Default:** `auto`
- **Accepts:** `auto` or a folder
- **Change it with:** `om config set OM_WALLPAPERS_DIR=<value>`
- **Then run:** `om core restart`
