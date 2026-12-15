package stream

import (
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestParseSpecAccepts(t *testing.T) {
	cases := []struct {
		in   string
		want []PortPair
	}{
		{"47989", []PortPair{{47989, 0}}},
		{` "47989" `, []PortPair{{47989, 0}}},
		{"53:5353", []PortPair{{53, 5353}}},
		{"100-102", []PortPair{{100, 0}, {101, 0}, {102, 0}}},
		{"100-101:200-201", []PortPair{{100, 200}, {101, 201}}},
		{"7, 9-10 ,11:12", []PortPair{{7, 0}, {9, 0}, {10, 0}, {11, 12}}},
		{"5-5", []PortPair{{5, 0}}},
		{"1,65535", []PortPair{{1, 0}, {65535, 0}}},
	}
	for _, c := range cases {
		got, probs := ParseSpec(LabelUDP, "svc", c.in)
		if len(probs) > 0 || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: got %v %v, want %v", c.in, got, probs, c.want)
		}
	}
}

func TestParseSpecRefuses(t *testing.T) {
	var many []string
	for i := 1; i <= MaxSpecPorts+1; i++ {
		many = append(many, strconv.Itoa(i))
	}
	cases := map[string]string{
		"":                      "is empty",
		"  ":                    "is empty",
		"1,,2":                  "empty item",
		"1,":                    "empty item",
		"0":                     "not a port",
		"65536":                 "not a port",
		"-1":                    "not a port",
		"+5":                    "not a port",
		"1_000":                 "not a port",
		"1e3":                   "not a port",
		"99999999999999":        "not a port",
		"abc":                   "not a port",
		"5-3":                   "not a port",
		"1-2-3":                 "not a port",
		"1:2:3":                 "host side",
		"10:0":                  "host side",
		"10:":                   "host side",
		"1-3:10-11":             "same length",
		"1:2-3":                 "same length",
		"5,5":                   "container port 5 twice",
		"5,4-6":                 "container port 5 twice",
		"1:9,2:9":               "host port 9 twice",
		"1-2:9-10,3:10":         "host port 10 twice",
		strings.Join(many, ","): "more than 64",
		"1-65":                  "more than 64",
	}
	for in, want := range cases {
		got, probs := ParseSpec(LabelTCP, "svc", in)
		if got != nil || len(probs) != 1 || !strings.Contains(probs[0], want) || !strings.HasPrefix(probs[0], "svc: om.tcp ") {
			t.Errorf("%q: got %v %v, want one problem containing %q", in, got, probs, want)
		}
	}
}

func TestParseDatagramMeta(t *testing.T) {
	m, probs := ParseDatagramMeta(map[string]string{}, "s", 443, 8443)
	if m != nil || probs != nil {
		t.Fatal("no label is not an error")
	}
	m, probs = ParseDatagramMeta(map[string]string{"om.udp": "100-101,5:2000", "dashboard.scope": "Public", "om.log": "OFF"}, "s", 443, 8443)
	if probs != nil || len(m.Ports) != 3 || m.Scope != "public" || m.Log != "off" {
		t.Fatalf("%+v %v", m, probs)
	}
	for _, v := range []string{"1:80", "1:443", "1:8443", "1:444", "x"} {
		if m, probs := ParseDatagramMeta(map[string]string{"om.udp": v}, "s", 443, 8443); m != nil || len(probs) != 1 || !strings.HasPrefix(probs[0], "s: ") {
			t.Errorf("%q: %+v %v", v, m, probs)
		}
	}
	if m, _ := ParseDatagramMeta(map[string]string{"om.udp": "1:444"}, "s", 8443, 8443); m != nil {
		t.Error("444 carries the VPN's HTTP/3 whatever the edge ports are")
	}
}
