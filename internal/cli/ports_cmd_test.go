package cli

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/registry"
	"github.com/Chitakasa/om/internal/state"
)

// portsApp is an om whose core is not running, on a machine where another om holds the default ports.
func portsApp(t *testing.T, answer string, taken ...int) (*App, *bytes.Buffer) {
	t.Helper()
	a := sandboxApp(t)
	var out bytes.Buffer
	a.Out, a.Interactive, a.In = &out, true, bufio.NewReader(strings.NewReader(answer))
	fake := func([]string) state.Result { return state.Result{Code: 1} }
	a.Run, a.Eng.Run = fake, fake
	held := map[int]bool{}
	for _, p := range taken {
		held[p] = true
	}
	a.PortTaken = func(_ string, p int) bool { return held[p] }
	if err := a.Core.EnsureCorePrerequisites(); err != nil {
		t.Fatal(err)
	}
	priv, pub, stream := state.PrivatePortBase, state.PublicPortBase, state.StreamPortBase
	t.Cleanup(func() { state.SetPortBases(priv, pub, stream) })
	return a, &out
}

func TestTakenPortsAreReplacedByAFreeSetOnAYes(t *testing.T) {
	a, out := portsApp(t, "\n", 80, 443, 20000, 23007) // the first spare set is partly taken
	a.offerFreePorts("podman")
	http, https := a.Settings().EdgePorts()
	priv, pub, stream, problem := a.Settings().PortBases()
	if http != 8082 || https != 8445 || priv != 26000 || pub != 27000 || stream != 28000 || problem != "" {
		t.Errorf("%d %d %d %d %d %q\n%s", http, https, priv, pub, stream, problem, out.String())
	}
	if state.PrivatePortBase != 26000 {
		t.Error("the running command kept the old block")
	}
}

func TestPortsStayOtherwise(t *testing.T) {
	for name, c := range map[string]struct {
		answer      string
		interactive bool
		taken       []int
	}{"no": {"n\n", true, []int{80}}, "free": {"\n", true, nil}, "no terminal": {"", false, []int{80}}, "closed input": {"", true, []int{80}}} {
		a, out := portsApp(t, c.answer, c.taken...)
		a.Interactive = c.interactive
		a.offerFreePorts("podman")
		if http, _ := a.Settings().EdgePorts(); http != 80 {
			t.Errorf("%s: moved to %d\n%s", name, http, out.String())
		}
	}
}

func TestEveryPublishedPortIsAsked(t *testing.T) {
	for name, held := range map[string]int{"raw TCP block": 22000, "inside the raw TCP block": 22150, "public block": 21007} {
		t.Run(name, func(t *testing.T) { // the bases are process state: each case restores them
			a, out := portsApp(t, "\n", held)
			a.offerFreePorts("podman")
			_, _, stream, _ := a.Settings().PortBases()
			if http, _ := a.Settings().EdgePorts(); http != 80 || stream != 25000 {
				t.Errorf("http %d, stream block %d\n%s", http, stream, out.String())
			}
		})
	}
}

func TestAReservedStreamPortThatIsTakenIsNamed(t *testing.T) {
	a, out := portsApp(t, "", 25565)
	port := 25565
	if _, err := a.Reg.AssignStreamSlots("game", map[string]registry.StreamMeta{"mc": {HostPort: &port, ContainerPort: 25565}}); err != nil {
		t.Fatal(err)
	}
	a.offerFreePorts("podman")
	if !strings.Contains(out.String(), "25565 of game/mc") || strings.Contains(out.String(), "Use free ones") {
		t.Error(out.String())
	}
}

func TestAFirstStartOfAnInstalledOmTakesFreePortsUnasked(t *testing.T) {
	a, out := portsApp(t, "", 80)
	a.Interactive, a.D.Embedded = false, true
	os.RemoveAll(filepath.Join(a.D.State, "bin"))
	a.offerFreePorts("podman")
	if http, _ := a.Settings().EdgePorts(); http != 8081 || !strings.Contains(out.String(), "First start here") {
		t.Errorf("%d\n%s", http, out.String())
	}
}
