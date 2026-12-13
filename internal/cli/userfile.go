package cli

import "github.com/Ludocius/creep/internal/config"

// What happened to the user config file, shown by `config explain` (#515).
const (
	userRead     = "read"
	userAbsent   = "absent"
	userReplaced = "not read: --config replaces the user and project files"
	userNoHome   = "not read: no home directory"
)

// userLayerFile is the user config file the loader looks for: its full path,
// empty without a home directory, and whether it was read.
type userLayerFile struct {
	path   string
	status string
}

// lookForUserFile is the user file before it is read: absent until the
// loader reads it, or not read at all when --config replaces it or there is
// no home directory.
func lookForUserFile(configPath string) userLayerFile {
	path, ok := userConfigPath()
	switch {
	case configPath != "":
		return userLayerFile{path: path, status: userReplaced}
	case !ok:
		return userLayerFile{status: userNoHome}
	default:
		return userLayerFile{path: path, status: userAbsent}
	}
}

// entry is the user_file row of `config explain --format json`, after the
// mode and gate rows. The path comes from the environment and is escaped as
// in text output: the JSON encoder alone leaves bidi runes raw.
func (u userLayerFile) entry() config.Entry {
	return config.Entry{Key: "user_file", Value: escapeControl(u.path), Source: u.status}
}

// line is the user file in text output, printed under the table so a long
// home directory does not widen every row. The path is escaped but not
// quoted, so a Windows path keeps single backslashes.
func (u userLayerFile) line() string {
	if u.path == "" {
		return "user file: " + u.status
	}
	return "user file: " + escapeControl(u.path) + " (" + u.status + ")"
}
