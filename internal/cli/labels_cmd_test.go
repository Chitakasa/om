package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Chitakasa/om/internal/scaffold"
)

// A label with no line in scaffold's inputs would be missing its control in the panel's Settings form.
func TestEveryLabelSaysHowAFormAsksForIt(t *testing.T) {
	for _, g := range scaffold.AllLabels() {
		for _, l := range g.Items {
			input, choices := scaffold.LabelInput(l.Name)
			switch {
			case input == "":
				t.Errorf("%s: add it to labelInputs (internal/scaffold/inputs.go)", l.Name)
			case input == "switch" && len(choices) != 1, input == "choice" && len(choices) < 2:
				t.Errorf("%s: a %s with choices %q", l.Name, input, choices)
			}
		}
	}
}

// Every label the program reads is in the tables, so `om labels`, the panel's form and `om edit --label` have it.
func TestEveryLabelTheCodeReadsIsListed(t *testing.T) {
	notLabels := []string{"om.caddy", "om.cmd", "om.exe", "om.env", "om.nft", "om.pf", "om.core", "om.project", "om.workspace", "om.jvm", "om.policy.seen", "om.template"}
	listed := map[string]bool{}
	for _, g := range scaffold.AllLabels() {
		for _, l := range g.Items {
			listed[l.Name] = true
		}
	}
	name := regexp.MustCompile(`"((?:om|dashboard|workspace)(?:\.[a-z_]+)+)"`)
	filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range name.FindAllStringSubmatch(string(b), -1) {
			if !listed[m[1]] && !contains(notLabels, m[1]) {
				t.Errorf("%s reads %q, which no label table has", path, m[1])
				listed[m[1]] = true
			}
		}
		return nil
	})
}
