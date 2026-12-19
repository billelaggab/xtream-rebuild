package api

import "testing"

func TestUploadKind(t *testing.T) {
	cases := []struct {
		raw  string
		want string
		ok   bool
	}{
		{"", "artwork", true},
		{"artwork", "artwork", true},
		{"ARTWORK", "artwork", true},
		{"audio", "audio", true},
		{" video ", "", false},
		{"exe", "", false},
	}
	for _, tc := range cases {
		got, ok := uploadKind(tc.raw)
		if ok != tc.ok || got != tc.want {
			t.Errorf("uploadKind(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestUploadLocalName(t *testing.T) {
	cases := []struct {
		source string
		kind   string
		name   string
		ok     bool
	}{
		{"/uploads/audio/1700000000-0123456789abcdef.mp3", "audio", "1700000000-0123456789abcdef.mp3", true},
		{"http://192.168.0.110:8090/uploads/audio/1700000000-0123456789abcdef.mp3", "audio", "1700000000-0123456789abcdef.mp3", true},
		{"/uploads/artwork/1700000000-0123456789abcdef.png", "artwork", "1700000000-0123456789abcdef.png", true},
		{"/uploads/audio/../secret.mp3", "", "", false},
		{"/uploads/audio/not-a-upload.mp3", "", "", false},
		{"/uploads/video/1700000000-0123456789abcdef.mp4", "", "", false},
		{"https://example.com/stream.mp3", "", "", false},
		{"", "", "", false},
	}
	for _, tc := range cases {
		kind, name, ok := uploadLocalName(tc.source)
		if ok != tc.ok || kind != tc.kind || name != tc.name {
			t.Errorf("uploadLocalName(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.source, kind, name, ok, tc.kind, tc.name, tc.ok)
		}
	}
}

func TestValidateAudioSource(t *testing.T) {
	valid := []string{
		"http://example.com/radio.mp3",
		"https://example.com/live.m3u8",
		"rtsp://example.com/stream",
		"/uploads/audio/1700000000-0123456789abcdef.mp3",
		"http://localhost:8080/uploads/audio/1700000000-0123456789abcdef.ogg",
	}
	for _, s := range valid {
		if !validateAudioSource(s) {
			t.Errorf("validateAudioSource(%q) = false, want true", s)
		}
	}
	invalid := []string{
		"",
		"   ",
		"/uploads/artwork/1700000000-0123456789abcdef.png",
		"/uploads/audio/evil.mp3",
		"file:///etc/passwd",
		"javascript:alert(1)",
	}
	for _, s := range invalid {
		if validateAudioSource(s) {
			t.Errorf("validateAudioSource(%q) = true, want false", s)
		}
	}
}

func TestUploadContentType(t *testing.T) {
	cases := map[string]string{
		"a.mp3":  "audio/mpeg",
		"a.m4a":  "audio/mp4",
		"a.aac":  "audio/aac",
		"a.flac": "audio/flac",
		"a.ogg":  "audio/ogg",
		"a.wav":  "audio/wav",
		"a.opus": "audio/ogg",
		"a.png":  "image/png",
		"a.jpg":  "image/jpeg",
		"a.jpeg": "image/jpeg",
		"a.webp": "image/webp",
		"a.avif": "image/avif",
	}
	for name, want := range cases {
		if got := uploadContentType(name); got != want {
			t.Errorf("uploadContentType(%q) = %q, want %q", name, got, want)
		}
	}
}
