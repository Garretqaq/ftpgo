package updater

import (
	"strconv"
	"strings"
)

// SemVer is the strict subset of Semantic Versioning 2.0.0 the updater accepts:
// MAJOR.MINOR.PATCH with optional pre-release and build metadata. Versions are
// compared as required by the spec, and build metadata never affects ordering.
type SemVer struct {
	Major int
	Minor int
	Patch int
	Pre   string
	Build string
}

// ParseSemVer parses a version string. A leading "v" is accepted because Git
// tags carry it, nothing else is lenient: partial versions and malformed
// pre-release identifiers are rejected.
func ParseSemVer(raw string) (SemVer, error) {
	var v SemVer
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	if s == "" || strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
		return v, newErrorf(CodeManifestInvalid, "empty or malformed version %q", raw)
	}
	core := s
	if i := strings.IndexByte(s, '+'); i >= 0 {
		core = s[:i]
		v.Build = s[i+1:]
		if err := validateIdentifiers(v.Build, true); err != nil {
			return v, newErrorf(CodeManifestInvalid, "invalid build metadata in %q", raw)
		}
	}
	if i := strings.IndexByte(core, '-'); i >= 0 {
		v.Pre = core[i+1:]
		core = core[:i]
		if err := validateIdentifiers(v.Pre, false); err != nil {
			return v, newErrorf(CodeManifestInvalid, "invalid pre-release in %q", raw)
		}
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return v, newErrorf(CodeManifestInvalid, "version %q must be MAJOR.MINOR.PATCH", raw)
	}
	nums := make([]int, 3)
	for i, p := range parts {
		if p == "" || (len(p) > 1 && p[0] == '0') {
			return v, newErrorf(CodeManifestInvalid, "invalid numeric component in %q", raw)
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, newErrorf(CodeManifestInvalid, "invalid numeric component in %q", raw)
		}
		nums[i] = n
	}
	v.Major, v.Minor, v.Patch = nums[0], nums[1], nums[2]
	return v, nil
}

func validateIdentifiers(s string, allowLeadingZeroNumber bool) error {
	if s == "" {
		return newErrorf(CodeManifestInvalid, "empty identifier")
	}
	for _, part := range strings.Split(s, ".") {
		if part == "" {
			return newErrorf(CodeManifestInvalid, "empty identifier")
		}
		numeric := true
		for _, r := range part {
			isDigit := r >= '0' && r <= '9'
			isLetter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
			if !isDigit && !isLetter && r != '-' {
				return newErrorf(CodeManifestInvalid, "invalid character")
			}
			if !isDigit {
				numeric = false
			}
		}
		if !allowLeadingZeroNumber && numeric && len(part) > 1 && part[0] == '0' {
			return newErrorf(CodeManifestInvalid, "numeric pre-release identifiers must not have leading zeros")
		}
	}
	return nil
}

func (v SemVer) String() string {
	s := strconv.Itoa(v.Major) + "." + strconv.Itoa(v.Minor) + "." + strconv.Itoa(v.Patch)
	if v.Pre != "" {
		s += "-" + v.Pre
	}
	if v.Build != "" {
		s += "+" + v.Build
	}
	return s
}

// IsPrerelease reports whether the version carries pre-release identifiers.
func (v SemVer) IsPrerelease() bool { return v.Pre != "" }

// Compare returns -1, 0 or 1. Build metadata is ignored, as SemVer requires.
func (v SemVer) Compare(o SemVer) int {
	if c := compareInt(v.Major, o.Major); c != 0 {
		return c
	}
	if c := compareInt(v.Minor, o.Minor); c != 0 {
		return c
	}
	if c := compareInt(v.Patch, o.Patch); c != 0 {
		return c
	}
	switch {
	case v.Pre == o.Pre:
		return 0
	case v.Pre == "":
		return 1
		// A release outranks any of its pre-releases.
	case o.Pre == "":
		return -1
	}
	return comparePrerelease(v.Pre, o.Pre)
}

func compareInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func comparePrerelease(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		if c := comparePreIdentifier(as[i], bs[i]); c != 0 {
			return c
		}
	}
	return compareInt(len(as), len(bs))
}

func comparePreIdentifier(a, b string) int {
	an, aNum := parseNumeric(a)
	bn, bNum := parseNumeric(b)
	switch {
	case aNum && bNum:
		return compareIntInt(an, bn)
	case aNum:
		return -1 // numeric identifiers rank lower than alphanumeric ones.
	case bNum:
		return 1
	}
	return strings.Compare(a, b)
}

func parseNumeric(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return n, true
}

func compareIntInt(a, b int) int { return compareInt(a, b) }
