package cli

// The formula (docs/DESIGN.md, "The formula"): om(declaration) = Gate → Derive → Deliver → Verify. Every command does one
// of these on what the user declared (compose files and labels), or is om's own lifecycle and settings, or an interface
// that shows or reads. A command that fits none is a candidate for removal, and a new one must say which it is: TestEveryCommandHasAStage.
const (
	stageDeclare = "declare"   // the user's statement: create, change or remove what om is told about
	stageGate    = "gate"      // check the statement against om's laws and the user's consent
	stageDerive  = "derive"    // work out what the statement implies: pins, secrets, routes, networks, logins
	stageDeliver = "deliver"   // make it so, to the containers or to the host (boot, timers, firewall), when it is asked
	stageVerify  = "verify"    // read what is real and say so, from the engine's own facts
	stageLife    = "lifecycle" // om itself: install, upgrade, remove, and its own settings
	stageFace    = "interface" // shows or reads what exists: docs, version, completion, the panel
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
	"firewall": stageDeliver, "boot": stageDeliver, "autosync": stageDeliver, "schedule": stageDeliver,

	"status": stageVerify, "logs": stageVerify, "doctor": stageVerify, "drift": stageVerify, "log": stageVerify,
	"fsck": stageVerify, "scan": stageVerify, "ports": stageVerify, "list": stageVerify, "notify": stageVerify,

	"setup": stageLife, "upgrade": stageLife, "uninstall": stageLife, "config": stageLife,

	"docs": stageFace, "completion": stageFace, "version": stageFace, "ui": stageFace,
}
