package cli

import "runtime/debug"

// buildCommit is the commit Go stamped into the binary, so that two builds of one version can be told apart.
func buildCommit() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	rev, changed := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			changed = s.Value == "true"
		}
	}
	if len(rev) < 7 {
		return ""
	}
	if changed {
		return rev[:7] + "+changes"
	}
	return rev[:7]
}
