package agent

import "runtime/debug"

// ReleaseVersion is set by the release builder, never by workspace configuration.
var ReleaseVersion = ""

func buildVersion(release string, info *debug.BuildInfo) string {
	if release != "" {
		return release
	}
	if info != nil {
		if info.Main.Version != "" && info.Main.Version != "(devel)" {
			return info.Main.Version
		}
		revision, dirty := "", false
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				revision = setting.Value
			case "vcs.modified":
				dirty = setting.Value == "true"
			}
		}
		if len(revision) > 12 {
			revision = revision[:12]
		}
		if revision != "" {
			version := "dev+" + revision
			if dirty {
				version += ".dirty"
			}
			return version
		}
	}
	return "dev"
}

func runtimeVersion() string {
	info, _ := debug.ReadBuildInfo()
	return buildVersion(ReleaseVersion, info)
}

// Version returns the same build identity exposed by MCP.
func Version() string { return runtimeVersion() }
