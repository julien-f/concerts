package web

import (
	"runtime/debug"
	"testing"
)

func TestBuildVersion(t *testing.T) {
	t.Parallel()
	vcs := func(modified string) *debug.BuildInfo {
		return &debug.BuildInfo{Settings: []debug.BuildSetting{
			{Key: "vcs", Value: "git"},
			{Key: "vcs.revision", Value: "cacda66f0600dd009387fb16cfd9c1fe5480554e"},
			{Key: "vcs.time", Value: "2026-12-17T09:52:13Z"},
			{Key: "vcs.modified", Value: modified},
		}}
	}
	for _, tc := range []struct {
		name string
		info *debug.BuildInfo
		want string
	}{
		{"clean", vcs("false"), "cacda66 (commit du 17/12 à 10" + nbsp + "h" + nbsp + "52)"},
		{"modified", vcs("true"), "cacda66 (commit du 17/12 à 10" + nbsp + "h" + nbsp + "52, modifié)"},
		{"no time, short", &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc"}}}, "abc"},
		{"no vcs", &debug.BuildInfo{Settings: []debug.BuildSetting{{Key: "-trimpath", Value: "true"}}}, ""},
		{"no info", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := buildVersion(tc.info); got != tc.want {
				t.Errorf("buildVersion = %q, want %q", got, tc.want)
			}
		})
	}
}
