package platformimport

import "io/fs"

// fsMode turns unix st_mode bits (as zip stores them) into an fs.FileMode.
func fsMode(unix uint32) fs.FileMode {
	m := fs.FileMode(unix & 0o777)
	switch unix & 0o170000 {
	case 0o120000:
		m |= fs.ModeSymlink
	case 0o060000:
		m |= fs.ModeDevice
	}
	return m
}
