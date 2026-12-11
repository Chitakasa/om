package cli

// The formula (docs/DESIGN.md, "The formula"): om(declaration) = Gate → Derive → Deliver → Verify. Every command does one
// of these on what the user declared (compose files and labels), or acts on the host only when asked, or is about om
// itself. A command that fits none is a candidate for removal, and a new one must say which it is: TestEveryCommandHasAStage.
const (
	stageDeclare = "declare" // the user's statement: create, change or remove what om is told about
	stageGate    = "gate"    // check the statement against om's laws and the user's consent
	stageDerive  = "derive"  // work out what the statement implies: pins, secrets, routes, networks, logins
	stageDeliver = "deliver" // make it so: start, stop, update, sync, back up, run
	stageVerify  = "verify"  // read what is real and say so, from the engine's own facts
	stageHost    = "host"    // change this machine, only when explicitly asked (firewall, boot, timers, install)
	stageAbout   = "about"   // om itself: help, version, interfaces
)

// stageOf is the stage of every command.
var stageOf = map[string]string{
	"init": stageDeclare, "add": stageDeclare, "edit": stageDeclare, "labels": stageDeclare, "catalog": stageDeclare,
	"remove": stageDeclare, "rename": stageDeclare, "deinit": stageDeclare, "undeinit": stageDeclare,
	"disable": stageDeclare, "enable": stageDeclare, "scripts": stageDeclare,

	"check": stageGate, "policy": stageGate, "exposure": stageGate,

	"lock": stageDerive, "secrets": stageDerive, "routes": stageDerive, "reload": stageDerive, "network": stageDerive,
	"auth": stageDerive, "links": stageDerive, "egress": stageDerive, "vpn": stageDerive, "public": stageDerive,

	"start": stageDeliver, "stop": stageDeliver, "restart": stageDeliver, "down": stageDeliver, "update": stageDeliver,
	"sync": stageDeliver, "rollback": stageDeliver, "core": stageDeliver, "dev": stageDeliver, "run": stageDeliver,
	"script": stageDeliver, "shell": stageDeliver, "preview": stageDeliver, "backup": stageDeliver, "restore": stageDeliver, "prune": stageDeliver,

	"status": stageVerify, "logs": stageVerify, "doctor": stageVerify, "drift": stageVerify, "log": stageVerify,
	"fsck": stageVerify, "scan": stageVerify, "ports": stageVerify, "list": stageVerify, "notify": stageVerify,

	"firewall": stageHost, "boot": stageHost, "autosync": stageHost, "schedule": stageHost, "config": stageHost,
	"setup": stageHost, "upgrade": stageHost, "uninstall": stageHost,

	"docs": stageAbout, "completion": stageAbout, "version": stageAbout, "ui": stageAbout,
}
