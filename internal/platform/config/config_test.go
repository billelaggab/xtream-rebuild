package config

import "testing"

func TestMediaRootList(t *testing.T) {
	t.Setenv("MEDIA_ROOTS", "movies=/media/movies, series = /media/series ,broken")
	t.Setenv("MEDIA_DIR", "")
	got := Load().MediaRoots
	if got["movies"] != "/media/movies" || got["series"] != "/media/series" {
		t.Fatalf("unexpected media roots: %#v", got)
	}
	if got["broken"] != "broken" {
		t.Fatalf("bare path should derive a key, got %#v", got)
	}

	t.Setenv("MEDIA_ROOTS", "")
	t.Setenv("MEDIA_DIR", "/srv/media")
	got = Load().MediaRoots
	if len(got) != 1 || got["media"] != "/srv/media" {
		t.Fatalf("unexpected default media roots: %#v", got)
	}
}

func TestMediaExtensionList(t *testing.T) {
	t.Setenv("MEDIA_EXTENSIONS", "MP4, .mkv,mp4,, mov")
	got := Load().MediaExtensions
	want := []string{"mp4", "mkv", "mov"}
	if len(got) != len(want) {
		t.Fatalf("extensions = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("extensions = %#v, want %#v", got, want)
		}
	}

	t.Setenv("MEDIA_EXTENSIONS", "")
	got = Load().MediaExtensions
	if len(got) == 0 || got[0] != "mp4" {
		t.Fatalf("empty MEDIA_EXTENSIONS should fall back to defaults, got %#v", got)
	}
}
