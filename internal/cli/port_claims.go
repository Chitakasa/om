package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/Chitakasa/om/internal/settings"
	"github.com/Chitakasa/om/internal/state"
)

// Each account's om records the host ports it uses in <ClaimsDir>/<uid>, seven numbers, so another account's om avoids
// them even while that core is stopped. The folder is world-writable and sticky (like /tmp), made once by `om setup`;
// without it (or off Linux) ports are only probed. Another account's file is read as numbers and nothing else: at worst
// it makes om choose other ports.
const defaultClaimsDir = "/var/lib/om/ports.d"

func (s portSet) ranges() [][2]int {
	return [][2]int{{s.http, 1}, {s.https, 1}, {s.private, state.PortSlots}, {s.public, state.PortSlots},
		{s.stream, state.StreamPortSlots}, {s.guest, 1}, {s.guestTLS, 1}}
}

func (s portSet) overlaps(o portSet) bool {
	for _, a := range s.ranges() {
		for _, b := range o.ranges() {
			if a[0] < b[0]+b[1] && b[0] < a[0]+a[1] {
				return true
			}
		}
	}
	return false
}

func (a *App) claimsDir() string {
	if a.ClaimsDir == "" {
		return ""
	}
	if i, err := os.Stat(a.ClaimsDir); err != nil || !i.IsDir() {
		return ""
	}
	return a.ClaimsDir
}

// otherClaims are the port sets of the other accounts.
func (a *App) otherClaims() []portSet {
	dir := a.claimsDir()
	if dir == "" {
		return nil
	}
	entries, _ := os.ReadDir(dir)
	var out []portSet
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil || e.Name() == strconv.Itoa(os.Getuid()) || !e.Type().IsRegular() {
			continue
		}
		if i, err := e.Info(); err != nil || i.Size() > 128 {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var s portSet
		if _, err := fmt.Sscan(string(b), &s.http, &s.https, &s.private, &s.public, &s.stream, &s.guest, &s.guestTLS); err == nil {
			out = append(out, s)
		}
	}
	return out
}

func (a *App) claimed(s portSet) bool {
	for _, o := range a.otherClaims() {
		if s.overlaps(o) {
			return true
		}
	}
	return false
}

// currentPorts is the set this om's settings name.
func (a *App) currentPorts() portSet {
	s := a.Settings()
	var p portSet
	p.http, p.https = s.EdgePorts()
	p.private, p.public, p.stream, _ = s.PortBases()
	p.guest, p.guestTLS = s.GuestPorts()
	return p
}

// defaultPorts is what a new om.env names. Only these are moved unasked: any other set was chosen, by the user or by om.
func defaultPorts() portSet {
	return portSet{80, 443, settings.DefaultPrivateBase, settings.DefaultPublicBase, settings.DefaultStreamBase, 8080, 8443}
}

// recordClaim writes this om's ports, unless another account already claims one of them.
func (a *App) recordClaim() {
	dir := a.claimsDir()
	p := a.currentPorts()
	if dir == "" || a.claimed(p) {
		return
	}
	f, err := os.CreateTemp(dir, ".claim-*")
	if err != nil {
		return
	}
	defer os.Remove(f.Name()) // gone already when the rename worked
	_, err = fmt.Fprintln(f, p.http, p.https, p.private, p.public, p.stream, p.guest, p.guestTLS)
	if c := f.Close(); err == nil && c == nil && os.Chmod(f.Name(), 0o644) == nil {
		os.Rename(f.Name(), filepath.Join(dir, strconv.Itoa(os.Getuid())))
	}
}
