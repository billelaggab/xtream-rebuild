package api

import "testing"

func TestValidRemoteSourceURL(t *testing.T) {
	cases := []struct {
		name string
		kind string
		src  string
		want bool
	}{
		{"placeholder", "live", "#", false},
		{"empty", "live", "", false},
		{"https live", "live", "https://example.com/live.m3u8", true},
		{"http vod", "vod", "http://example.com/movie.mp4", true},
		{"rtmp live", "live", "rtmp://example.com/live/stream", true},
		{"udp live", "live", "udp://239.0.0.1:1234", true},
		{"rtmp vod rejected", "vod", "rtmp://example.com/movie", false},
		{"local file in url validator", "vod", "file:///media/movies/a.mp4", false},
		{"missing host", "live", "http://", false},
		{"unsupported scheme", "live", "ftp://example.com/a", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := validRemoteSourceURL(tc.kind, tc.src); got != tc.want {
				t.Fatalf("validRemoteSourceURL(%q, %q) = %v, want %v", tc.kind, tc.src, got, tc.want)
			}
		})
	}
}

func TestValidateContentSourceURL(t *testing.T) {
	s := &Server{}
	cases := []struct {
		name string
		kind string
		src  string
		want bool
	}{
		{"live placeholder", "live", "#", false},
		{"live https", "live", "https://example.com/live.m3u8", true},
		{"vod https", "vod", "https://example.com/movie.mp4", true},
		{"vod placeholder", "vod", "#", false},
		{"vod local without media library", "vod", "file:///media/movies/a.mp4", false},
		{"series https", "series", "https://example.com/ep.mp4", true},
		{"series rtmp rejected", "series", "rtmp://example.com/ep", false},
		{"radio remote audio", "radio", "https://example.com/stream.mp3", true},
		{"radio invalid", "radio", "not-a-url", false},
		{"radio upload", "radio", "/uploads/audio/1797696000-0123456789abcdef.mp3", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := s.validateContentSourceURL(tc.kind, tc.src); got != tc.want {
				t.Fatalf("validateContentSourceURL(%q, %q) = %v, want %v", tc.kind, tc.src, got, tc.want)
			}
		})
	}
}
