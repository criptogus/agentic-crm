package agent

import (
	"runtime/debug"
	"testing"
)

func TestBuildVersionDistinguishesReleaseAndDevelopment(t *testing.T) {
	tests := []struct {
		release string
		info    *debug.BuildInfo
		want    string
	}{
		{"v0.21.1", nil, "v0.21.1"},
		{"", nil, "dev"},
		{"", &debug.BuildInfo{Main: debug.Module{Version: "v0.21.1"}}, "v0.21.1"},
		{"", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}, Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "1234567890123456"}, {Key: "vcs.modified", Value: "true"}}}, "dev+123456789012.dirty"},
	}
	for _, tc := range tests {
		if got := buildVersion(tc.release, tc.info); got != tc.want {
			t.Fatalf("got %q want %q", got, tc.want)
		}
	}
}
