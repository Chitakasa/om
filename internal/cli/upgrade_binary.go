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
	// A system-wide install is root's: the new binary is fetched and checked as this user, and only the copy into place
	// runs under sudo, shown first (the way om firewall does). Windows and a run without a terminal cannot do that.
	asRoot := false
	probe, err := os.CreateTemp(dir, ".om-writable-")
	if err != nil {
		if a.GOOS == "windows" || !a.Interactive {
			return Die("om cannot replace %s: it was installed for the whole system. Run `om upgrade` in a terminal (it asks for sudo), or update it the way it was installed (`install.sh --system` again, or your package manager), then run `om core restart`.", a.Exe)
		}
		asRoot = true
	} else {
		probe.Close()
		os.Remove(probe.Name())
	}
	name := a.releaseBinaryName()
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
	fetchDir := dir
	if asRoot {
		stage, err := os.MkdirTemp("", "om-upgrade-")
		if err != nil {
			return Die("Not upgraded: %s", err)
		}
		defer os.RemoveAll(stage)
		fetchDir = stage
	}
	sudoInstall := func(src, dst string) error {
		cmd := []string{"sudo", "install", "-m", "0755", src, dst}
		a.p("  $ %s", strings.Join(cmd, " "))
		if a.Passthrough(cmd, "", nil) != 0 {
			return Die("Not upgraded: could not copy it into place with sudo.")
		}
		return nil
	}
	if a.GOOS != "linux" { // the dashboard container's build, before anything is replaced
		sidecar := "om-linux-" + runtime.GOARCH
		if err := a.Releases.Fetch(want, sidecar, filepath.Join(fetchDir, sidecar)); err != nil {
			return Die("Not upgraded: %s", err)
		}
		if asRoot {
			if err := sudoInstall(filepath.Join(fetchDir, sidecar), filepath.Join(dir, sidecar)); err != nil {
				return err
			}
		}
	}
	dest := a.Exe
	if a.GOOS == "windows" {
		dest += ".new"
	}
	if asRoot {
		dest = filepath.Join(fetchDir, name)
	}
	if err := a.Releases.Fetch(want, name, dest); err != nil {
		return Die("Not upgraded: %s", err)
	}
	if asRoot {
		if err := sudoInstall(dest, a.Exe); err != nil {
			return err
		}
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
	a.p("\033[32m✓ om upgraded to %s.\033[0m", want)
	a.p("  If this release changed the core's files, the next om command restarts the core on it: your services keep running, and the core's addresses pause for a few seconds. `om core restart` does it now.")
	return nil
}

// releaseBinaryName is the file of a release that is this machine's om.
func (a *App) releaseBinaryName() string {
	suffix := ""
	if a.GOOS == "windows" {
		suffix = ".exe"
	}
	return "om-" + a.GOOS + "-" + runtime.GOARCH + suffix
}
