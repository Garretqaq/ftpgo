package updater

import "testing"

func TestParseSemVer(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{"0.3.0", "0.3.0", false},
		{"v0.3.0", "0.3.0", false},
		{" 1.2.3 ", "1.2.3", false},
		{"1.2.3-rc.1", "1.2.3-rc.1", false},
		{"1.2.3+build.5", "1.2.3+build.5", false},
		{"1.2", "", true},
		{"1.2.3.4", "", true},
		{"01.2.3", "", true},
		{"1.2.3-", "", true},
		{"1.2.3-01", "", true},
		{"1.2.3-rc 1", "", true},
		{"1.2.3-rc/1", "", true},
		{"1.2.3-rc@1", "", true},
		{"1.2.3+build 1", "", true},
		{"1.2.3+build/1", "", true},
		{"", "", true},
		{"dev", "", true},
		{"v0.2.0-rc.1+build", "0.2.0-rc.1+build", false},
	}
	for _, tc := range cases {
		v, err := ParseSemVer(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseSemVer(%q) = %v, want an error", tc.in, v)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseSemVer(%q): %v", tc.in, err)
			continue
		}
		if v.String() != tc.want {
			t.Errorf("ParseSemVer(%q).String() = %q, want %q", tc.in, v.String(), tc.want)
		}
	}
}

func TestSemVerCompare(t *testing.T) {
	ordered := []string{
		"0.2.0-rc.1",
		"0.2.0",
		"0.3.0",
		"0.10.0",
		"1.0.0-alpha",
		"1.0.0-alpha.1",
		"1.0.0-alpha.beta",
		"1.0.0-beta",
		"1.0.0-beta.2",
		"1.0.0-beta.11",
		"1.0.0-rc.1",
		"1.0.0",
	}
	for i := 0; i < len(ordered); i++ {
		for j := 0; j < len(ordered); j++ {
			a, err := ParseSemVer(ordered[i])
			if err != nil {
				t.Fatalf("parse %q: %v", ordered[i], err)
			}
			b, err := ParseSemVer(ordered[j])
			if err != nil {
				t.Fatalf("parse %q: %v", ordered[j], err)
			}
			got := a.Compare(b)
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got != want {
				t.Errorf("Compare(%s, %s) = %d, want %d", ordered[i], ordered[j], got, want)
			}
		}
	}
}

func TestSemVerBuildMetadataIgnoredInCompare(t *testing.T) {
	a, _ := ParseSemVer("1.0.0+build.1")
	b, _ := ParseSemVer("1.0.0+build.2")
	if a.Compare(b) != 0 {
		t.Fatal("build metadata must not affect ordering")
	}
}
