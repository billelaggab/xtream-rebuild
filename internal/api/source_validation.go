package api

import (
	"net/url"
	"strings"
)

var validStreamTypes = map[string]bool{"live": true, "vod": true, "radio": true}

// validRemoteSourceURL validates URL-shaped stream sources. Local media files
// are handled separately because they must resolve inside MEDIA_ROOTS.
func validRemoteSourceURL(kind, source string) bool {
	s := strings.TrimSpace(source)
	if s == "" || s == "#" {
		return false
	}
	lower := strings.ToLower(s)
	schemes := []string{"http://", "https://"}
	if kind == "live" || kind == "radio" {
		schemes = append(schemes, "rtmp://", "rtmps://", "rtsp://", "udp://", "rtp://", "srt://")
	}
	matched := false
	for _, prefix := range schemes {
		if strings.HasPrefix(lower, prefix) {
			matched = true
			break
		}
	}
	if !matched {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" {
		return false
	}
	if strings.EqualFold(u.Scheme, "udp") || strings.EqualFold(u.Scheme, "rtp") || strings.EqualFold(u.Scheme, "srt") {
		// Multicast and SRT sources may encode the address as a host or opaque path.
		return u.Host != "" || u.Opaque != ""
	}
	return u.Host != ""
}

// validateContentSourceURL accepts real remote stream/media URLs, uploaded
// audio paths for radio, or local media files inside MEDIA_ROOTS for VOD and
// series episodes. Placeholder values such as "#" are rejected.
func (s *Server) validateContentSourceURL(kind, source string) bool {
	source = strings.TrimSpace(source)
	if source == "" || source == "#" {
		return false
	}
	if kind == "radio" {
		return validateAudioSource(source)
	}
	if validRemoteSourceURL(kind, source) {
		return true
	}
	if kind != "vod" && kind != "series" {
		return false
	}
	if !isLocalSource(source) {
		return false
	}
	if s.media == nil {
		return false
	}
	_, err := s.media.resolveLocalSource(source)
	return err == nil
}

func sourceValidationMessage(kind string) string {
	switch kind {
	case "radio":
		return "source_url must be an audio URL or an uploaded audio file"
	case "vod", "series":
		return "source_url must be an http(s) URL or an existing local media file inside MEDIA_ROOTS"
	default:
		return "source_url must be a valid stream URL (http, https, rtmp, rtsp, udp, rtp or srt)"
	}
}
