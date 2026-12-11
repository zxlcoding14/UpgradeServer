package upgrade

import "strconv"

// Version is the 4-segment numeric version used by Win32 FILEVERSION
// ("major.minor.patch.build"), matching DuilibCommon's UpgradeParseVersion /
// UpgradeCompareVersion semantics: missing segments are 0, leading zeros are
// stripped, and a non-digit terminates parsing.
type Version struct {
	Major int
	Minor int
	Patch int
	Build int
}

// ParseVersion parses "major[.minor[.patch[.build]]]" into a Version. It is
// deliberately lenient so that a garbage or empty string maps to 0.0.0.0,
// mirroring the client-side parser.
func ParseVersion(s string) Version {
	var v Version
	parts := splitDots(s)
	vals := [4]int{}
	for i := 0; i < len(parts) && i < 4; i++ {
		p := leadingDigits(parts[i])
		if p == "" {
			break
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			break
		}
		vals[i] = n
	}
	v.Major, v.Minor, v.Patch, v.Build = vals[0], vals[1], vals[2], vals[3]
	return v
}

// CompareVersion returns -1/0/+1 for a < b / a == b / a > b.
func CompareVersion(a, b string) int {
	va, vb := ParseVersion(a), ParseVersion(b)
	for _, pair := range [][2]int{
		{va.Major, vb.Major},
		{va.Minor, vb.Minor},
		{va.Patch, vb.Patch},
		{va.Build, vb.Build},
	} {
		if pair[0] < pair[1] {
			return -1
		}
		if pair[0] > pair[1] {
			return 1
		}
	}
	return 0
}

func splitDots(s string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == '.' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return out
}

func leadingDigits(s string) string {
	j := 0
	for j < len(s) && s[j] >= '0' && s[j] <= '9' {
		j++
	}
	return s[:j]
}
