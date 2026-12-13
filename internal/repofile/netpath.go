package repofile

import (
	"errors"
	"path/filepath"
	"runtime"
	"strings"
)

// The device and UNC rule is the gateway's (#487, #519). internal/gateway
// keeps its own copy because its layer-table row names no repofile import;
// internal/scanrun and internal/sandbox use this one (#527).

// errNetworkPath means a path, PATH entry or link target names a device
// or a UNC share. It is refused before any stat, because on Windows a stat
// of \\host\share opens an SMB session to that host.
var errNetworkPath = errors.New("device or network path")

// isDeviceOrUNC reports a Windows device path (\\.\, //./) or a UNC path
// (\\host\share). After a verbatim prefix (\\?\, \??\, //?/) only a drive
// letter or a Volume{GUID} is local; anything else, such as \\?\UNC\,
// \\?\GLOBALROOT\Device\Mup\ or \\?\pipe\, is a device or network path.
func isDeviceOrUNC(p string) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	if rest, ok := cutVerbatim(p); ok {
		return !isDriveOrVolume(rest)
	}
	return len(p) >= 2 && isSeparator(rune(p[0])) && isSeparator(rune(p[1]))
}

// isDriveOrVolume reports a path that starts with a drive letter and a
// colon, or with Volume{.
func isDriveOrVolume(p string) bool {
	if len(p) >= 2 && p[1] == ':' && 'a' <= p[0]|0x20 && p[0]|0x20 <= 'z' {
		return true
	}
	return len(p) >= len("Volume{") && strings.EqualFold(p[:len("Volume{")], "Volume{")
}

// stripVerbatim removes the Windows \\?\ and \??\ prefixes (and their
// forward-slash spelling), so a verbatim path compares like a normal one;
// \\?\UNC\host\share becomes \\host\share. A volume GUID path keeps no
// drive and is then refused as not absolute.
func stripVerbatim(p string) string {
	rest, ok := cutVerbatim(p)
	if !ok {
		return p
	}
	if len(rest) >= 4 && strings.EqualFold(rest[:4], `UNC\`) {
		return `\\` + rest[4:]
	}
	return rest
}

// cutVerbatim returns p without a Windows \\?\, \??\ or //?/ prefix, and
// whether it had one.
func cutVerbatim(p string) (string, bool) {
	if runtime.GOOS != "windows" {
		return p, false
	}
	for _, prefix := range []string{`\\?\`, `\??\`, `//?/`} {
		if len(p) >= len(prefix) && strings.EqualFold(p[:len(prefix)], prefix) {
			return p[len(prefix):], true
		}
	}
	return p, false
}

func isSeparator(r rune) bool { return r == filepath.Separator || r == '/' }
