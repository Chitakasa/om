// Package om carries the program's files inside the binary, so that one file is all there is to install.
package om

import "embed"

// Files are the core's compose file and what it mounts or builds, and the documents `om docs` reads. Core files are
// named one by one: a checkout may hold machine files under core/ that must never end up in a binary.
//
//go:embed core/compose.yml core/caddy/Caddyfile core/caddy/conf.d/00-info.caddy core/caddy/router/Caddyfile
//go:embed core/caddy/sockguard/Caddyfile core/egress/Containerfile core/tools/Containerfile
//go:embed docs/*.md docs/adr/*.md README.md CHANGELOG.md
var Files embed.FS
