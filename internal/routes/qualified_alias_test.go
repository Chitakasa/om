package routes

import "testing"

func TestRenderQualifiedAlias(t *testing.T) {
	if got := QualifiedAlias("restricted", "suwayomi"); got != "/restricted.suwayomi" {
		t.Errorf("QualifiedAlias = %q", got)
	}
	want := "# Private Alias: suwayomi (restricted)\nredir /restricted.suwayomi http://{host}:20007/\nredir /restricted.suwayomi/* http://{host}:20007/\n"
	if got := RenderQualifiedAlias("restricted", "suwayomi", 20007, false); got != want {
		t.Errorf("private:\n%s\nwant:\n%s", got, want)
	}
	want = "# Public Alias: suwayomi (restricted)\nredir /restricted.suwayomi http://{host}:21007/\nredir /restricted.suwayomi/* http://{host}:21007/\n"
	if got := RenderQualifiedAlias("restricted", "suwayomi", 21007, true); got != want {
		t.Errorf("public:\n%s\nwant:\n%s", got, want)
	}
}
