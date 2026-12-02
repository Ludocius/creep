package report

import "fmt"

// VendorNotProven names the cap on the repository's ignore patterns a walk
// went past, a pattern creep cannot match exactly as git does, or an
// ignore file creep cannot read whole without following a link, so no
// tree was proven vendor and every file was read, installs included (ADR
// 0039). Every format states it, so the operator knows why installed
// trees cost tokens; a v1 report written before it, or a run under every
// cap, has none.
type VendorNotProven string

// The caps, as vendortree names them. VendorCapWildcardUnits keeps the
// JSON v1 string "ignore_wildcard_bytes" although the cap counts wildcard
// units since #388: the wire value is a contract.
const (
	VendorCapRules         VendorNotProven = "ignore_rules"
	VendorCapNames         VendorNotProven = "ignore_names"
	VendorCapBytes         VendorNotProven = "ignore_bytes"
	VendorCapWildcardUnits VendorNotProven = "ignore_wildcard_bytes"
	VendorCapNameBytes     VendorNotProven = "ignore_name_bytes"
	VendorCapUnsupported   VendorNotProven = "ignore_unsupported_pattern"
	VendorCapUnreadable    VendorNotProven = "ignore_file_unreadable"
)

var vendorCapText = map[VendorNotProven]string{
	VendorCapRules:         "the .gitignore patterns hold too many patterns",
	VendorCapNames:         "the .gitignore patterns hold too many pattern names",
	VendorCapBytes:         "the .gitignore patterns hold too many pattern bytes",
	VendorCapWildcardUnits: "the .gitignore patterns hold too many wildcard pattern bytes, or too many ignore files hold wildcards",
	VendorCapNameBytes:     "the .gitignore patterns hold a pattern name too long",
	VendorCapUnsupported:   "the .gitignore patterns hold a pattern creep cannot match exactly as git does",
	VendorCapUnreadable:    "an ignore file is too large, a link or not a regular file",
}

// checkVendorNotProven refuses a cap this build does not name.
func checkVendorNotProven(v VendorNotProven) error {
	if _, ok := vendorCapText[v]; v != "" && !ok {
		return fmt.Errorf("%w: vendor_not_proven %q", ErrInvalid, v)
	}
	return nil
}

// Text is the warning every human-readable format prints, or "" for
// none. It holds the cap's ID and a fixed phrase, never repository text.
func (v VendorNotProven) Text() string {
	if v == "" {
		return ""
	}
	return fmt.Sprintf("warning: no tree proven vendor, every file read: %s (%s)", vendorCapText[v], v)
}
