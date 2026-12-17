package main

import (
	"strings"
	"testing"
)

func TestFFmpegArgs(t *testing.T) {
	args, dir, err := ffmpegArgs(5, "http://example.com/live.m3u8", "/hls")
	if err != nil {
		t.Fatal(err)
	}
	if dir != "/hls/live/5" && dir != `\hls\live\5` {
		t.Logf("dir=%q", dir)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"-i http://example.com/live.m3u8", "-c copy", "-f hls", "-hls_flags delete_segments+independent_segments+omit_endlist", "index.m3u8"} {
		if !strings.Contains(joined, want) {
			t.Errorf("args %q missing %q", joined, want)
		}
	}
	if strings.Contains(joined, "-re ") || strings.HasPrefix(joined, "-re") {
		t.Error("live sources must not use -re")
	}
}

func TestFFmpegArgsRepeatsLocalFile(t *testing.T) {
	args, _, err := ffmpegArgs(9, "sample.mp4", "/hls")
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-re -i sample.mp4") {
		t.Errorf("local file source should be read at native rate: %q", joined)
	}
}

func TestIsLiveSource(t *testing.T) {
	if !isLiveSource("HTTP://example.com/a") {
		t.Error("http should be live source")
	}
	if !isLiveSource("rtmp://example.com/live/a") {
		t.Error("rtmp should be live source")
	}
	if isLiveSource("C:\\video.mp4") || isLiveSource("/videos/a.mp4") {
		t.Error("local paths are not live sources")
	}
}

func TestTailBufferKeepsEnd(t *testing.T) {
	b := newTailBuffer(8)
	_, _ = b.Write([]byte("abcdef"))
	_, _ = b.Write([]byte("ghijkl"))
	if got := b.String(); got != "efghijkl" {
		t.Fatalf("got %q", got)
	}
}
