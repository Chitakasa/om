package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Chitakasa/om/internal/release"
)

// upgradeBinary replaces this binary with a published one, checked against the release's SHA256SUMS, and lets the
// new one take over the scheduled jobs and the dashboard.
func (a *App) upgradeBinary(ns Namespace) error {
	dir := filepath.Dir(a.Exe)
	probe, err := os.CreateTemp(dir, ".om-writable-")
	if err != nil {
		return Die("om cannot replace %s: it was installed for the whole system. Update it the way it was installed (`install.sh --system` again, or your package manager), then run `om core restart`.", a.Exe)
	}
	probe.Close()
	os.Remove(probe.Name())
	suffix := ""
	if a.GOOS == "windows" {
		suffix = ".exe"
	}
	name := "om-" + a.GOOS + "-" + runtime.GOARCH + suffix
	want, again := strings.TrimPrefix(ns.Str("release"), "v"), false
	if want == "" {
		if want, err = a.Releases.Latest(strings.Contains(a.Version, "-")); err != nil {
			return Die("Cannot ask for the newest release: %s", err)
		}
		if !release.Newer(want, a.Version) {
			if want == a.Version { // a release can be published again under its number: its checksum tells
				published, err := a.Releases.Sum(want, name)
				if err != nil {
					return Die("Cannot ask for the newest release: %s", err)
				}
				own, err := release.FileSum(a.Exe)
				if err != nil {
					return Die("Cannot read %s: %s", a.Exe, err)
				}
				again = own != published
			}
			if !again {
				a.p("\033[32m✓ om is up to date (%s).\033[0m", a.Version)
				return nil
			}
		}
	}
	if again {
		a.p("  This binary is not the published %s: replacing it with that one", want)
	} else {
		a.p("  %s → %s", a.Version, want)
	}
	if a.GOOS != "linux" { // the dashboard container's build, before anything is replaced
		sidecar := "om-linux-" + runtime.GOARCH
		if err := a.Releases.Fetch(want, sidecar, filepath.Join(dir, sidecar)); err != nil {
			return Die("Not upgraded: %s", err)
		}
	}
	dest := a.Exe
	if a.GOOS == "windows" {
		dest += ".new"
	}
	if err := a.Releases.Fetch(want, name, dest); err != nil {
		return Die("Not upgraded: %s", err)
	}
	if a.GOOS == "windows" { // a running program cannot be overwritten, but it can be renamed
		os.Remove(a.Exe + ".old")
		if err := os.Rename(a.Exe, a.Exe+".old"); err != nil {
			return Die("Not upgraded: %s", err)
		}
		if err := os.Rename(dest, a.Exe); err != nil {
			os.Rename(a.Exe+".old", a.Exe)
			return Die("Not upgraded: %s", err)
		}
	}
	if code := a.Passthrough([]string{a.Exe, "_prepare"}, "", nil); code != 0 {
		return Die("om %s is installed, but preparing it failed (exit %d): run `om setup`.", want, code)
	}
	if ns.Bool("core") {
		if code := a.Passthrough([]string{a.Exe, "core", "restart"}, "", nil); code != 0 {
			return Die("om core restart failed (exit %d): run `om doctor`.", code)
		}
		a.p("\033[32m✓ om upgraded to %s; the core runs it.\033[0m", want)
		return nil
	}
	a.p("\033[32m✓ om upgraded to %s.\033[0m If CHANGELOG.md says the core's configuration changed, run `om core restart`.", want)
	return nil
}
