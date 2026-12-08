package firewall

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Chitakasa/om/internal/py"
)

func (f *Firewall) sudoAll(steps [][]string) bool {
	for _, s := range steps {
		if !f.Sudo(s) {
			return false
		}
	}
	return true
}

// Apply writes and installs the firewall: sudo steps on Linux and macOS, a script to run from an elevated
// PowerShell on Windows.
func (f *Firewall) Apply() (bool, error) {
	others, err := f.others()
	if err != nil {
		return false, err
	}
	if extra := f.newExtras(); len(others) > 0 && len(extra) > 0 &&
		(f.Confirm == nil || !f.Confirm("  Other accounts use this firewall. Open your extra ports "+strings.Join(extra, ", ")+" on this machine?")) {
		fmt.Fprintln(f.Out, "  Left as it is.")
		return false, nil
	}
	next := func() string { return f.RenderNft(Ports(f.ExtraTCP()), Ports(f.ExtraUDP())) }
	if !f.mayTouch(next) {
		return false, nil
	}
	path, err := f.Generate()
	if err != nil {
		return false, err
	}
	switch {
	case f.linux():
		if _, err := f.LookPath("nft"); err != nil {
			fmt.Fprintln(f.Out, "\033[31m✗ nftables (nft) is not installed.\033[0m")
			return false, nil
		}
		var steps [][]string
		if f.EntryDir != "" {
			entry, err := f.writeEntry()
			if err != nil {
				return false, err
			}
			steps = [][]string{{"install", "-d", "-m755", f.EntryDir}, {"install", "-m644", entry, filepath.Join(f.EntryDir, f.entryName())}}
		}
		return f.sudoAll(append(steps, [][]string{
			{"install", "-m644", path, "/etc/om-firewall.nft"},
			{"install", "-m644", filepath.Join(f.D.Firewall, "om-firewall.service"), "/etc/systemd/system/om-firewall.service"},
			{"systemctl", "daemon-reload"},
			{"systemctl", "enable", "om-firewall"},
			{"systemctl", "restart", "om-firewall"},
		}...)), nil
	case f.macos():
		ok := f.sudoAll([][]string{
			{"install", "-m644", path, "/etc/pf.anchors/om"},
			{"pfctl", "-a", "om", "-f", "/etc/pf.anchors/om"},
			{"pfctl", "-E"},
		})
		fmt.Fprintln(f.Out, "  To keep it across reboots, add to /etc/pf.conf:\n"+
			"    rdr-anchor \"om\"    (after the other rdr-anchor lines)\n"+
			"    anchor \"om\"\n    load anchor \"om\" from \"/etc/pf.anchors/om\"")
		return ok, nil
	}
	fmt.Fprintf(f.Out, "Run this from an elevated PowerShell:\n  powershell -ExecutionPolicy Bypass -File \"%s\"\n", path)
	return true, nil
}

// Remove takes the firewall off.
func (f *Firewall) Remove() bool {
	others, err := f.others()
	if err != nil {
		fmt.Fprintf(f.Out, "\033[31m✗ %s\033[0m\n", err)
		return false
	}
	if len(others) > 0 {
		// an installed table of an account without an entry would be lost: ask, as when applying
		return f.mayTouch(func() string { return f.renderNft(others) }) && f.leave(others)
	}
	if !f.mayTouch(nil) {
		return false
	}
	switch {
	case f.linux():
		if f.EntryDir != "" {
			if _, err := os.Stat(filepath.Join(f.EntryDir, f.entryName())); err == nil {
				f.Sudo([]string{"rm", "-f", filepath.Join(f.EntryDir, f.entryName())})
			}
		}
		f.Sudo([]string{"systemctl", "disable", "--now", "om-firewall"}) // the unit may not exist: not an error
		f.Sudo([]string{"nft", "delete", "table", "inet", "om_guard"})   // nor may the table (the unit's stop removed it)
		return f.Status() != "active"
	case f.macos():
		return f.Sudo([]string{"pfctl", "-a", "om", "-F", "all"})
	}
	fmt.Fprintln(f.Out, "Run from an elevated PowerShell:\n  Get-NetFirewallRule -Group \"om\" | Remove-NetFirewallRule")
	return true
}

// newExtras are this om's extra ports that the installed table does not open yet.
func (f *Firewall) newExtras() []string {
	open, _ := ruleSummary(f.read(f.NftInstalled))
	var out []string
	for proto, ports := range map[string][]string{"tcp": Ports(f.ExtraTCP()), "udp": Ports(f.ExtraUDP())} {
		for _, p := range ports {
			if !slices.Contains(open, proto+" "+p) {
				out = append(out, proto+" "+p)
			}
		}
	}
	slices.Sort(out)
	return out
}

// leave takes only this om's rules out: the table is rebuilt from the other accounts' entries.
func (f *Firewall) leave(others []Entry) bool {
	if err := os.MkdirAll(f.D.Firewall, 0o755); err != nil {
		return false
	}
	path := filepath.Join(f.D.Firewall, "om.nft")
	if err := os.WriteFile(path, []byte(f.renderNft(others)), 0o644); err != nil {
		return false
	}
	fmt.Fprintf(f.Out, "  %d other account(s) use this firewall: it stays, without your rules.\n", len(others))
	return f.sudoAll([][]string{
		{"rm", "-f", filepath.Join(f.EntryDir, f.entryName())},
		{"install", "-m644", path, "/etc/om-firewall.nft"},
		{"systemctl", "restart", "om-firewall"},
	})
}

// Installed reports that om's firewall has been applied on this host before (so re-applying it changes nothing else).
func (f *Firewall) Installed() bool {
	if f.macos() {
		_, err := f.ReadFile(f.PfInstalled)
		return err == nil
	}
	return f.Status() == "active"
}

// Status is "active", "inactive" or "unknown" (checking may need privileges).
func (f *Firewall) Status() string {
	switch {
	case f.linux():
		if py.Strip(f.Run([]string{"systemctl", "is-active", "om-firewall"}).Stdout) == "active" {
			return "active"
		}
		return "inactive"
	case f.macos():
		return "unknown"
	}
	r := f.Run([]string{"powershell", "-NoProfile", "-Command", "(Get-NetFirewallRule -Group om -ErrorAction SilentlyContinue | Measure-Object).Count"})
	if s := py.Strip(r.Stdout); s != "" && s != "0" {
		return "active"
	}
	return "inactive"
}
