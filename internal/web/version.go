package web

import (
	"runtime/debug"
	"strings"
	"time"
)

// buildVersion is the build's commit as /status shows it, « cacda66 (commit du 17/12 à 10 h 52) », or "" when
// the binary carries no VCS information (tests, go run).
func buildVersion(info *debug.BuildInfo) string {
	if info == nil {
		return ""
	}
	var rev, at string
	var modified bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.time":
			at = s.Value
		case "vcs.modified":
			modified = s.Value == "true"
		}
	}
	if rev == "" {
		return ""
	}
	v := rev[:min(7, len(rev))]
	var notes []string
	if t, err := time.Parse(time.RFC3339, at); err == nil {
		notes = append(notes, "commit du "+dayTimeBare(t)) // the commit's time, not the build's
	}
	if modified {
		notes = append(notes, "modifié")
	}
	if len(notes) > 0 {
		v += " (" + strings.Join(notes, ", ") + ")"
	}
	return v
}
