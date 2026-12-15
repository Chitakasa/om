package udpconf

import (
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	c, err := Parse("# x\nidle 30s\nallow 10.0.0.2\nallow ::ffff:10.0.0.3\nroute :5000 router:5000\nroute 127.0.0.1:5001 a_b-c.d:9\n")
	if err != nil || c.Idle != 30*time.Second || len(c.Allow) != 2 || c.Allow[1] != netip.MustParseAddr("10.0.0.3") || len(c.Routes) != 2 {
		t.Fatalf("%+v %v", c, err)
	}
	if c, err := Parse(""); err != nil || c.Idle != DefaultIdle || len(c.Routes) != 0 {
		t.Fatalf("%+v %v", c, err)
	}
	for in, want := range map[string]string{
		"route :5000":                      "line 1",
		"route :0 a:1":                     "listen port",
		"route :65536 a:1":                 "listen port",
		"route host:5000 a:1":              "not an address",
		"route :5000 a":                    "not name:port",
		"route :5000 :9":                   "not name:port",
		"route :5000 a b:9":                "cannot read",
		"route :5000 a;rm:9":               "not a name",
		"route :5000 a:9\nroute :5000 b:9": "twice",
		"idle 1s":                          "idle must be",
		"idle 5h":                          "idle must be",
		"allow nothing":                    "allow needs an address",
		"allow":                            "cannot read",
		"listen :5000":                     "cannot read",
		"route :5000 a:1x":                 "target port",
		"route :+5000 a:1":                 "listen port",
	} {
		if _, err := Parse(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", in, err, want)
		}
	}
	var many strings.Builder
	for i := 0; i <= MaxRoutes; i++ {
		fmt.Fprintf(&many, "route :%d a:1\n", 1+i%60000+i/60000)
	}
	if _, err := Parse(many.String()); err == nil {
		t.Error("too many routes accepted")
	}
}

func TestRenderParsesBack(t *testing.T) {
	text := Render("om UDP edge.\nGenerated.", []string{"10.0.0.2"}, []Route{{":6", "b:1"}, {":5", "a:1"}})
	c, err := Parse(text)
	if err != nil || len(c.Routes) != 2 || c.Routes[0].Listen != ":5" || !strings.HasPrefix(text, "# om UDP edge.\n# Generated.\nallow") {
		t.Fatalf("%q %+v %v", text, c, err)
	}
}
