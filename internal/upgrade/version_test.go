package upgrade

import "testing"

func TestParseVersion(t *testing.T) {
	cases := []struct {
		in   string
		want Version
	}{
		{"1.2.3.4", Version{1, 2, 3, 4}},
		{"1.2.3", Version{1, 2, 3, 0}},
		{"1.2", Version{1, 2, 0, 0}},
		{"1", Version{1, 0, 0, 0}},
		{"", Version{}},
		{"garbage", Version{}},
		{"1.02.3.4", Version{1, 2, 3, 4}}, // leading zero stripped (matches client)
		{"10.0.0.0", Version{10, 0, 0, 0}},
		{"2.0.0.0-beta", Version{2, 0, 0, 0}}, // non-digit terminates segment
	}
	for _, c := range cases {
		if got := ParseVersion(c.in); got != c.want {
			t.Errorf("ParseVersion(%q) = %+v, want %+v", c.in, got, c.want)
		}
	}
}

func TestCompareVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0.0", "1.0.0.0", 0},
		{"1.0.0.1", "1.0.0.0", 1},
		{"1.10.0.0", "1.9.0.0", 1}, // numeric, not lexicographic
		{"2.0.0.0", "1.9.9.9", 1},
		{"1.0.0.0", "1.0.1.0", -1},
		{"", "1.0.0.0", -1},
		{"1.0.0.0", "", 1},
	}
	for _, c := range cases {
		if got := CompareVersion(c.a, c.b); got != c.want {
			t.Errorf("CompareVersion(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
