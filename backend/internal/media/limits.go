package media

import "strings"

// IsAudioVideoMIME reports whether a sniffed type gets the audio/video limit.
// application/ogg is included: Go sniffs .ogg and .oga files as that type.
func IsAudioVideoMIME(m string) bool {
	return strings.HasPrefix(m, "audio/") || strings.HasPrefix(m, "video/") || m == "application/ogg"
}

// avMB is the audio/video limit. It is never below the general limit, so an
// install that raised MaxSizeMB before the separate limit existed keeps its cap.
func (c Config) avMB() int { return max(c.MaxAVSizeMB, c.MaxSizeMB) }

// LimitMBFor is the per-file limit in MB for a sniffed MIME type.
func (c Config) LimitMBFor(sniffed string) int {
	if IsAudioVideoMIME(sniffed) {
		return c.avMB()
	}
	return c.MaxSizeMB
}

// LimitBytesFor is LimitMBFor in bytes.
func (c Config) LimitBytesFor(sniffed string) int64 {
	return int64(c.LimitMBFor(sniffed)) << 20
}

// LargestMB is the largest per-file limit of any type.
func (c Config) LargestMB() int { return max(c.MaxSizeMB, c.avMB()) }
