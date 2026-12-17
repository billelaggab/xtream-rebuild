package api

import (
	"testing"
)

func TestParseStreamFile(t *testing.T) {
	cases := []struct {
		in     string
		id     int64
		ext    string
		wantOK bool
	}{
		{"12.m3u8", 12, "m3u8", true},
		{"7.TS", 7, "ts", true},
		{"0.ts", 0, "", false},
		{"abc.ts", 0, "", false},
		{"12", 0, "", false},
		{"-5.ts", 0, "", false},
	}
	for _, tc := range cases {
		id, ext, ok := parseStreamFile(tc.in)
		if ok != tc.wantOK || id != tc.id || ext != tc.ext {
			t.Errorf("parseStreamFile(%q) = (%d, %q, %v), want (%d, %q, %v)", tc.in, id, ext, ok, tc.id, tc.ext, tc.wantOK)
		}
	}
}

func TestSessionKeyStableAndScoped(t *testing.T) {
	a := sessionKeyFor(1, 2, "1.2.3.4", "VLC", "hls")
	b := sessionKeyFor(1, 2, "1.2.3.4", "VLC", "hls")
	if a != b || len(a) != 64 {
		t.Fatalf("expected stable 64-char key, got %q vs %q", a, b)
	}
	c := sessionKeyFor(1, 2, "1.2.3.5", "VLC", "hls")
	if a == c {
		t.Fatal("different client IP must produce a different session key")
	}
}

func TestAttrEscape(t *testing.T) {
	got := attrEscape("News \"HD\"\nChannel")
	if got != "News 'HD' Channel" {
		t.Fatalf("unexpected escape: %q", got)
	}
}

func TestSegmentNameRegex(t *testing.T) {
	valid := []string{"seg_00001.ts", "index.m3u8", "init.mp4", "abc-def_1.m4s"}
	for _, name := range valid {
		if !segmentNameRE.MatchString(name) {
			t.Errorf("expected %q to be valid", name)
		}
	}
	invalid := []string{"../secret.ts", "a/b.ts", "seg.ts/../../x", "index.ts.bak", "", "seg_1.ts%00"}
	for _, name := range invalid {
		if segmentNameRE.MatchString(name) {
			t.Errorf("expected %q to be rejected", name)
		}
	}
}
