package firewall

// One machine has one om table. With EntryDir set (an installed om on Linux), each account's `om firewall apply` also
// installs its rules there as data (root-owned, <uid>.json), and every apply builds the table from all entries, so no
// account replaces another's. Entries are checked before they are rendered: nothing but port numbers, addresses and
// plain names reaches the ruleset, and an entry's address limits may only name its own ports. An entry that fails the
// check stops the apply (its limits are never dropped silently).

import (
	"encoding/json"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// DefaultEntryDir holds the entries.
const DefaultEntryDir = "/etc/om-firewall.d"

// Entry is what one account's om needs from the host firewall.
type Entry struct {
	Owner        string        `json:"owner"` // its om.env
	Front        []string      `json:"front"` // front door, TCP
	FrontUDP     []string      `json:"front_udp"`
	Guest        []string      `json:"guest"`
	Private      string        `json:"private"`
	Public       string        `json:"public"`
	StreamPriv   []string      `json:"stream_private"`
	StreamPub    []string      `json:"stream_public"`
	UDPPriv      []string      `json:"udp_private"`
	UDPPub       []string      `json:"udp_public"`
	NoLogUDP     []string      `json:"no_log_udp"`
	VPNIPs       []string      `json:"vpn_ips"`
	ExtraTCP     []string      `json:"extra_tcp"`
	ExtraUDP     []string      `json:"extra_udp"`
	NoLog        []string      `json:"no_log"`
	Fallback     []string      `json:"fallback_sources"` // VPN devices allowed on the private tier
	HasFallback  bool          `json:"has_fallback"`
	FallbackIPs  []string      `json:"fallback_ips"`
	Restrictions []Restriction `json:"restrictions"`
}

// entry describes this om as it is now.
func (f *Firewall) entry(extraTCP, extraUDP []string) Entry {
	priv, pub := ServicePortRanges()
	e := Entry{Owner: f.D.UserEnv, Front: f.IngressTCP(), FrontUDP: f.IngressUDP(), Guest: VPNPublicTCP(),
		Private: priv, Public: pub, VPNIPs: f.VPNIPs(), ExtraTCP: extraTCP, ExtraUDP: extraUDP}
	e.StreamPriv, e.StreamPub = f.StreamFirewallPorts()
	e.UDPPriv, e.UDPPub = f.DatagramFirewallPorts()
	for _, p := range f.Reg.NoLogUDPPorts() {
		e.NoLogUDP = append(e.NoLogUDP, strconv.Itoa(p))
	}
	for _, p := range f.Reg.NoLogPorts() {
		e.NoLog = append(e.NoLog, strconv.Itoa(p))
	}
	e.FallbackIPs, e.Fallback, e.HasFallback = f.vpnFallback()
	for _, r := range f.Restrictions() {
		e.Restrictions = append(e.Restrictions, Restriction{r.Key, plain(f.expand(r.Pol))})
	}
	return e
}

// plain is a rule with its lists as text, so it reads back from JSON as it was written. An empty allow list stays a
// list (nobody), apart from none at all (everybody).
func plain(p Policy) Policy {
	out := Policy{}
	for k, v := range p {
		if v != nil {
			out[k] = append([]string{}, list(v)...)
		}
	}
	return out
}

var entryKeyRE = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,128}$`)

// check reports what in an entry must not reach the ruleset.
func (e Entry) check() error {
	if strings.ContainsAny(e.Owner, "\r\n") {
		return fmt.Errorf("owner is not one line")
	}
	ports := slices.Concat(e.Front, e.FrontUDP, e.Guest, []string{e.Private, e.Public}, e.StreamPriv, e.StreamPub, e.UDPPriv, e.UDPPub)
	for _, p := range slices.Concat(ports, e.ExtraTCP, e.ExtraUDP, e.NoLog, e.NoLogUDP) {
		if !portSpecRE.MatchString(p) {
			return fmt.Errorf("%q is not a port", p)
		}
	}
	for _, a := range slices.Concat(e.VPNIPs, e.FallbackIPs) {
		if _, err := netip.ParseAddr(a); err != nil {
			return fmt.Errorf("%q is not an address", a)
		}
	}
	nets := slices.Clone(e.Fallback)
	for _, r := range e.Restrictions {
		if !entryKeyRE.MatchString(r.Key) {
			return fmt.Errorf("%q is not a rule name", r.Key)
		}
		for _, p := range slices.Concat(list(r.Pol["ports"]), list(r.Pol["udp"])) {
			if !slices.Contains(ports, p) && !slices.ContainsFunc(ports, func(span string) bool { return within(p, span) }) {
				return fmt.Errorf("rule %s limits port %s, which is not this om's", r.Key, p)
			}
		}
		for _, a := range list(r.Pol["daddr"]) {
			if _, err := netip.ParseAddr(a); err != nil {
				return fmt.Errorf("%q is not an address", a)
			}
		}
		nets = slices.Concat(nets, list(r.Pol["allow"]), list(r.Pol["deny"]))
	}
	for _, n := range nets {
		if _, ok := parseNet(n); !ok {
			return fmt.Errorf("%q is not an address or range", n)
		}
	}
	return nil
}

// within reports a single port inside a "from-to" range.
func within(port, span string) bool {
	lo, hi, _ := strings.Cut(span, "-")
	p, e1 := strconv.Atoi(port)
	a, e2 := strconv.Atoi(lo)
	b, e3 := strconv.Atoi(hi)
	return e1 == nil && e2 == nil && e3 == nil && p >= a && p <= b
}

var entryFileRE = regexp.MustCompile(`^[0-9]+\.json$`)

func (f *Firewall) entryName() string { return strconv.Itoa(os.Getuid()) + ".json" }

// others are the other accounts' entries.
func (f *Firewall) others() ([]Entry, error) {
	if f.EntryDir == "" || !f.linux() {
		return nil, nil
	}
	files, err := os.ReadDir(f.EntryDir)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var out []Entry
	for _, file := range files {
		if !entryFileRE.MatchString(file.Name()) || file.Name() == f.entryName() {
			continue
		}
		path := filepath.Join(f.EntryDir, file.Name())
		var e Entry
		b, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(b, &e)
		}
		if err == nil {
			err = e.check()
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w (fix or remove it)", path, err)
		}
		out = append(out, e)
	}
	return out, nil
}

// writeEntry writes this om's entry beside the generated ruleset, ready to install.
func (f *Firewall) writeEntry() (string, error) {
	b, err := json.MarshalIndent(f.entry(Ports(f.ExtraTCP()), Ports(f.ExtraUDP())), "", "  ")
	if err != nil {
		return "", err
	}
	path := filepath.Join(f.D.Firewall, "om-entry.json")
	return path, os.WriteFile(path, append(b, '\n'), 0o644)
}

// OMPorts are this om's host ports.
func (f *Firewall) OMPorts() []string { return f.entry(nil, nil).OMPorts() }

// NftInLog is this om's connection log line.
func (f *Firewall) NftInLog(forward bool) string {
	return nftInLog([]Entry{f.entry(nil, nil)}, forward)
}
