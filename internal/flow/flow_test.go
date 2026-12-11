package flow

import (
	"bufio"
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/wizard"
)

func sample() Flow {
	return Flow{Key: "t", Command: "add", Steps: []Step{
		{ID: "what", Kind: Choice, Ask: "What?", Options: []Option{
			{Label: "App", Value: "app", Then: []Step{
				{ID: "name", Kind: Text, Ask: "Name", Arg: "name", Required: true},
				{ID: "kind", Kind: Choice, Ask: "Kind", Options: []Option{
					{Label: "Web", Value: "web"},
					{Label: "TCP", Value: "tcp", Set: map[string]string{"no_web": "true", "label:om.tcp": "{port}"}}}},
				{ID: "port", Kind: Text, Ask: "Port", Arg: "port", Suggest: "port", Default: "8080"},
				{ID: "more", Kind: Section, Ask: "More", Steps: []Step{
					{ID: "egress", Kind: Choice, Ask: "Out", Label: "om.egress", Options: []Option{
						{Label: "None", Value: ""}, {Label: "Learn", Value: "learn"},
						{Label: "Hosts", Value: "hosts", Then: []Step{{ID: "hosts", Kind: Text, Ask: "Hosts", Label: "om.egress"}}}}},
					{ID: "data", Kind: List, Ask: "Data", Arg: "data"}}}}},
			{Label: "Script", Value: "script", Then: []Step{{ID: "script", Kind: List, Ask: "Names", Arg: "script", Required: true}}}}}},
		Derive: []Derive{{When: []Cond{Is("egress", "learn"), IsSet("data", true)}, To: "label:om.policy.allow", Value: "egress"}}}
}

func TestAnswersBecomeTheCommandsArguments(t *testing.T) {
	f := sample()
	got := f.Args(Answers{"what": "app", "name": "db", "kind": "tcp", "port": "6379", "egress": "hosts", "hosts": "a.org", "data": "/d\n\n/e"})
	want := map[string]any{"name": "db", "port": "6379", "no_web": true, "data": []any{"/d", "/e"}, "label": []any{"om.tcp=6379", "om.egress=a.org"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %#v\nwant %#v", got, want)
	}
	// a branch not taken gives nothing; a default and a derived label do
	got = f.Args(Answers{"what": "app", "name": "x", "egress": "learn", "data": "/d", "script": "ignored"})
	want = map[string]any{"name": "x", "port": "8080", "data": []any{"/d"}, "label": []any{"om.egress=learn", "om.policy.allow=egress"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %#v\nwant %#v", got, want)
	}
	if got := f.Args(Answers{"what": "app", "port": "", "suggest.port": "5432"}); got["port"] != "" && got["port"] != nil {
		t.Errorf("an answer, even empty, beats a suggestion: %#v", got)
	}
	if got := f.Args(Answers{"what": "app", "suggest.port": "5432"}); got["port"] != "5432" {
		t.Errorf("a suggestion beats the default: %#v", got)
	}
}

func TestPrefillPicksTheBranchTheFlagsBelongTo(t *testing.T) {
	f := sample()
	ans, fixed := f.Prefill(map[string]string{"script": "a\nb"})
	if ans["what"] != "script" || !fixed["what"] || ans["script"] != "a\nb" {
		t.Fatalf("%v %v", ans, fixed)
	}
	ans, fixed = f.Prefill(map[string]string{"name": "x"}, "name") // a quiet argument answers its step only
	if fixed["what"] || ans["name"] != "x" {
		t.Fatalf("%v %v", ans, fixed)
	}
}

func TestSummarySaysUnopenedSectionsNothing(t *testing.T) {
	f := sample()
	rows := f.Summary(Answers{"what": "app", "name": "x", "kind": "web"})
	for _, r := range rows {
		if r.Ask == "Out" {
			t.Fatalf("an unopened section was summarised: %+v", rows)
		}
	}
	rows = f.Summary(Answers{"what": "app", "name": "x", "kind": "web", "egress": "learn"})
	if r := rows[len(rows)-1]; r.Ask != "Out" || r.Label != "om.egress=learn" {
		t.Fatalf("%+v", rows)
	}
}

func TestTheTerminalWalksChoicesListsAndSections(t *testing.T) {
	f := sample()
	var out bytes.Buffer
	in := bufio.NewReader(strings.NewReader("1\nBad\nok\n2\n\n1\n1\n/d\n-\n/e\n\n2\n"))
	k := Asker{P: &wizard.Prompter{In: in, Out: &out}, Out: &out,
		Check: func(c, v string, _ Answers) string {
			if v == "Bad" {
				return "not that"
			}
			return ""
		},
		Command: func(a Answers) string { return "om add …" }}
	f.Steps[0].Options[0].Then[0].Check = "x"
	ans := Answers{}
	if err := k.Walk(f.Steps, ans, nil); err != nil {
		t.Fatal(err)
	}
	if ans["name"] != "ok" || ans["kind"] != "tcp" || ans["port"] != "8080" {
		t.Fatalf("%v\n%s", ans, out.String())
	}
	if err := k.Customise(Sections(f.Steps, ans), ans); err != nil { // More: Out = None, data /d, cleared, /e; Done
		t.Fatalf("%v\n%s", err, out.String())
	}
	if ans["data"] != "/e" || !strings.Contains(out.String(), "not that") || !strings.Contains(out.String(), "same as: om add …") {
		t.Fatalf("%v\n%s", ans, out.String())
	}
}

func TestSubstAndConditions(t *testing.T) {
	a := Answers{"x": "1", "y": ""}
	if Subst("{x}-{y}-{z}{", a) != "1--{" {
		t.Error(Subst("{x}-{y}-{z}{", a))
	}
	if !Holds([]Cond{Is("x", "1"), IsSet("y", false)}, a) || Holds([]Cond{IsSet("x", false)}, a) || Holds([]Cond{Is("z", "1")}, a) {
		t.Error("conditions")
	}
}
