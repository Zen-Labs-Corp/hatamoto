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

// DefaultDocMB is the document limit when the owner has not set one and the
// host has not set MEDIA_MAX_SIZE_MB.
const DefaultDocMB = 50

// Overrides are the owner's limits in MB; nil or <=0 = the default.
type Overrides struct{ DocMB, AVMB *int }

// AVMaxMB is the audio/video limit (never below the general limit).
func (c Config) AVMaxMB() int { return c.avMB() }

// Effective is the per-request config; MaxSizeMB and MaxAVSizeMB are the
// limits to apply. Call it on the host ceilings (Service.Limits does).
func (c Config) Effective(o Overrides) Config {
	e := c
	base := DefaultDocMB
	if c.DefaultSizeMB > 0 {
		base = c.DefaultSizeMB
	}
	e.MaxSizeMB = min(base, c.MaxSizeMB)
	if o.DocMB != nil && *o.DocMB > 0 {
		e.MaxSizeMB = min(*o.DocMB, c.MaxSizeMB)
	}
	e.MaxAVSizeMB = c.avMB()
	if o.AVMB != nil && *o.AVMB > 0 {
		e.MaxAVSizeMB = min(*o.AVMB, c.avMB())
	}
	return e
}

// SetHostLimits applies the env ceilings; an explicit general size is also
// the default. A size of zero or less leaves the built-in value.
func (c *Config) SetHostLimits(sizeMB, avMB int) {
	if sizeMB > 0 {
		c.MaxSizeMB, c.DefaultSizeMB = sizeMB, sizeMB
	}
	if avMB > 0 {
		c.MaxAVSizeMB = avMB
	}
}
