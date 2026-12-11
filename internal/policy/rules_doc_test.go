package policy

import (
	"os"
	"strings"
	"testing"
)

// docs/COMPOSE-RULES.md is what a chat AI is given: it must name everything the gate refuses, so the AI's file is not
// refused for a rule the document never mentioned. A rule added to the gate fails here until the document has it.
func TestTheRulesForAChatAINameEverythingTheGateRefuses(t *testing.T) {
	b, err := os.ReadFile("../../docs/COMPOSE-RULES.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	need := func(what, s string) {
		if !strings.Contains(doc, s) {
			t.Errorf("COMPOSE-RULES.md does not mention %s %q", what, s)
		}
	}
	for _, r := range append(append([]string{}, Waivable...), Laws...) {
		need("the rule", "`"+r+"`")
	}
	for c := range defaultCaps {
		need("the capability", c)
	}
	for _, k := range hostNamespaces {
		need("the namespace setting", k)
	}
	for o := range unconfined {
		if strings.Contains(o, "=") {
			need("the security option", o)
		}
	}
	for _, p := range sensitivePaths[1:] {
		need("the folder", p)
	}
	for _, p := range userMedia {
		need("the folder", p)
	}
	for _, h := range sensitiveHome[1:] {
		need("the home folder", "~/"+h)
	}
	need("the secret form", "./secrets/")
	need("a built value", "x-om-template")
	need("the waiver", AllowLabel)
}
