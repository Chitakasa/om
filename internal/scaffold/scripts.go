package scaffold

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ScriptLangs are the languages `om add --script` writes in: each has the extension `om run` knows it by.
var ScriptLangs = []string{"bash", "sh", "python", "powershell"}

// HostLangs are the languages a host project's start script can be written in (a shell runs its start command).
var HostLangs = []string{"bash", "sh", "powershell"}

// DockerfileBase is the image a new project's Dockerfile starts from: the Alpine version om's core pins.
const DockerfileBase = "docker.io/library/alpine:3.24"

var scriptNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// ValidScriptName reports a script's name: letters, digits, - and _ (its extension comes from the language).
func ValidScriptName(s string) bool { return scriptNameRE.MatchString(s) }

// ValidScriptFolder reports a folder below scripts/: "" for scripts/ itself, else up to three names joined by /.
func ValidScriptFolder(s string) bool {
	if s == "" {
		return true
	}
	parts := strings.Split(s, "/")
	if len(parts) > 3 {
		return false
	}
	for _, p := range parts {
		if !ValidScriptName(p) {
			return false
		}
	}
	return true
}

// ScriptExt is the file extension of a language.
func ScriptExt(lang string) string {
	switch lang {
	case "python":
		return ".py"
	case "powershell":
		return ".ps1"
	}
	return ".sh"
}

// DefaultScriptLang is the language a new script gets when none is named: PowerShell on Windows, bash elsewhere.
func DefaultScriptLang(goos string) string {
	if goos == "windows" {
		return "powershell"
	}
	return "bash"
}

// OneLine reports text that can sit on one line of a script or a compose file: no line breaks or control characters.
func OneLine(s string) bool {
	return !strings.ContainsFunc(s, func(c rune) bool { return c < 32 || c == 127 })
}

// ScriptText is a new script: what runs it, the one line `om scripts` shows (desc), strict error handling, and body
// (a placeholder when ""). `om run` starts it in the workspace folder with WORKSPACE_ROOT and the rest set.
func ScriptText(lang, name, desc, body string) string {
	if desc == "" {
		desc = name + ": say what it does on this line (om scripts shows it)"
	}
	about := "Run it with om run; it starts in the workspace folder, with WORKSPACE_ID, WORKSPACE_ROOT and DATA_DIR set."
	switch lang {
	case "python":
		if body == "" {
			body = "    print(" + strconv.Quote(name+": nothing here yet") + ")\n"
		}
		return "#!/usr/bin/env python3\n\"\"\"" + desc + "\n\n" + about + "\n\"\"\"\n\nimport os\nimport sys\n\n\ndef main() -> int:\n" + body +
			"    return 0\n\n\nif __name__ == \"__main__\":\n    sys.exit(main())\n"
	case "powershell":
		if body == "" {
			body = "Write-Output '" + name + ": nothing here yet'\n"
		}
		return "<#\n" + desc + "\n\n" + about + "\n#>\n$ErrorActionPreference = 'Stop'\nSet-StrictMode -Version Latest\n\n" + body
	case "sh":
		if body == "" {
			body = "echo '" + name + ": nothing here yet'\n"
		}
		return "#!/bin/sh\n# " + desc + "\n#\n# " + about + "\nset -eu\n\n" + body
	}
	if body == "" {
		body = "echo '" + name + ": nothing here yet'\n"
	}
	return "#!/usr/bin/env bash\n# " + desc + "\n#\n# " + about + "\nset -euo pipefail\n\n" + body
}

// HostStartBody is the body of a host project's start script: into its folder, then its start command.
func HostStartBody(lang, name, start string) string {
	if lang == "powershell" {
		return "Set-Location (Join-Path $env:WORKSPACE_ROOT 'projects/" + name + "')\n" + start + "\n"
	}
	return "cd \"${WORKSPACE_ROOT:?run it with om run}/projects/" + name + "\"\nexec " + start + "\n"
}

// DockerfileText is a new project's Dockerfile: a start to edit, built by `om start`.
func DockerfileText(name string, port int) string {
	return fmt.Sprintf("# The image om builds for %s (`om start %s` builds it again after a change). Edit freely.\n"+
		"FROM %s\nWORKDIR /app\nCOPY . .\nEXPOSE %d\n"+
		"CMD [\"sh\", \"-c\", \"echo 'Edit projects/%s/Dockerfile: replace this line with what starts your code'; sleep infinity\"]\n",
		name, name, DockerfileBase, port, name)
}
