package report

import "fmt"

// VendorNotProven names the cap on the repository's ignore patterns a walk
// went past, or a pattern creep cannot match exactly as git does, so no tree was proven vendor and every file was read,
// installs included (ADR 0039). Every format states it, so the operator
// knows why installed trees cost tokens; a v1 report written before it,
// or a run under every cap, has none.
type VendorNotProven string

// The caps, as vendortree names them.
const (
	VendorCapRules         VendorNotProven = "ignore_rules"
	VendorCapNames         VendorNotProven = "ignore_names"
	VendorCapBytes         VendorNotProven = "ignore_bytes"
	VendorCapWildcardBytes VendorNotProven = "ignore_wildcard_bytes"
	VendorCapNameBytes     VendorNotProven = "ignore_name_bytes"
	VendorCapUnsupported   VendorNotProven = "ignore_unsupported_pattern"
)

var vendorCapText = map[VendorNotProven]string{
	VendorCapRules:         "too many patterns",
	VendorCapNames:         "too many pattern names",
	VendorCapBytes:         "too many pattern bytes",
	VendorCapWildcardBytes: "too many wildcard pattern bytes",
	VendorCapNameBytes:     "a pattern name too long",
	VendorCapUnsupported:   "a pattern creep cannot match exactly as git does",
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
	return fmt.Sprintf("warning: no tree proven vendor, every file read: the .gitignore patterns hold %s (%s)", vendorCapText[v], v)
}
