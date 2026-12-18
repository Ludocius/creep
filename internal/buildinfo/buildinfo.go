package buildinfo

import (
	"runtime"
	"runtime/debug"
)

// Set at link time:
//
//	-ldflags "-X github.com/Ludocius/creep/internal/buildinfo.version=v0.1.0
//	          -X github.com/Ludocius/creep/internal/buildinfo.commit=abc1234"
var (
	version string
	commit  string
)

const unknown = "unknown"

// Info identifies a build.
type Info struct {
	Version   string
	Commit    string
	GoVersion string
}

// Get returns the build info of the running binary.
func Get() Info {
	return resolve(version, commit, debug.ReadBuildInfo)
}

// resolve prefers link-time values and falls back to embedded build info.
func resolve(ldVersion, ldCommit string, read func() (*debug.BuildInfo, bool)) Info {
	info := Info{Version: ldVersion, Commit: ldCommit, GoVersion: runtime.Version()}
	bi, ok := read()
	if ok && bi != nil {
		fillFromBuildInfo(&info, bi)
	}
	if info.Version == "" {
		info.Version = "dev"
	}
	if info.Commit == "" {
		info.Commit = unknown
	}
	return info
}

func fillFromBuildInfo(info *Info, bi *debug.BuildInfo) {
	if info.Version == "" && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		info.Version = bi.Main.Version
	}
	if bi.GoVersion != "" {
		info.GoVersion = bi.GoVersion
	}
	if info.Commit != "" {
		return
	}
	info.Commit = vcsCommit(bi.Settings)
	if info.Commit == "" {
		info.Commit = moduleCommit(bi.Main)
	}
}

// FromModuleProxy reports whether the running binary was built by go
// install from the module proxy: the main module then carries a checksum,
// which a build from a checkout never does. creep update leaves such a
// binary to go install (ADR 0047).
func FromModuleProxy() bool {
	return fromModuleProxy(debug.ReadBuildInfo)
}

func fromModuleProxy(read func() (*debug.BuildInfo, bool)) bool {
	bi, ok := read()
	return ok && bi != nil && bi.Main.Sum != ""
}

// moduleCommit describes a build from the module proxy (go install
// pkg@version), which embeds no vcs.revision but does carry the module
// checksum, so a user can still tell which build they run.
func moduleCommit(main debug.Module) string {
	if main.Version == "" || main.Version == "(devel)" {
		return ""
	}
	if main.Sum == "" {
		return "not embedded (go install)"
	}
	return "not embedded (go install, module " + main.Sum + ")"
}

func vcsCommit(settings []debug.BuildSetting) string {
	var revision, modified string
	for _, s := range settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			modified = s.Value
		}
	}
	if revision == "" {
		return ""
	}
	if modified == "true" {
		return revision + "-dirty"
	}
	return revision
}
