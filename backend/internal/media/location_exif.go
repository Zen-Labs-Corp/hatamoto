package media

import (
	"encoding/binary"
	"errors"
)

// errBadEXIF: the TIFF structure could not be walked safely; the caller drops
// the whole EXIF payload instead of storing it.
var errBadEXIF = errors.New("malformed exif")

const (
	tagGPSIFD   = 0x8825
	maxIFDCount = 4096
)

// exifTypeSize returns the byte size of one value of a TIFF field type.
func exifTypeSize(t uint16) (int, bool) {
	switch t {
	case 1, 2, 6, 7:
		return 1, true
	case 3, 8:
		return 2, true
	case 4, 9, 11:
		return 4, true
	case 5, 10, 12:
		return 8, true
	}
	return 0, false
}

// scrubGPS removes the GPS IFD from a TIFF/EXIF block IN PLACE without
// changing its length: it zeroes the GPS IFD and its out-of-line values, then
// drops the 0x8825 entry from IFD0. No other offset moves. Returns
// changed=false when there is no GPS IFD. tiff starts at the byte-order mark.
// Only an unwalkable IFD0 is an error; a damaged GPS IFD still loses its IFD0
// entry, so the rest of the block (Orientation) survives.
func scrubGPS(tiff []byte) (changed bool, err error) {
	if len(tiff) < 8 {
		return false, errBadEXIF
	}
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return false, errBadEXIF
	}
	if bo.Uint16(tiff[2:4]) != 42 {
		return false, errBadEXIF
	}
	size := uint64(len(tiff))
	ifd0 := uint64(bo.Uint32(tiff[4:8]))
	if ifd0+2 > size {
		return false, errBadEXIF
	}
	n := uint64(bo.Uint16(tiff[ifd0:]))
	if n > maxIFDCount {
		return false, errBadEXIF
	}
	end0 := ifd0 + 2 + 12*n + 4
	if end0 > size {
		return false, errBadEXIF
	}
	entry := uint64(0)
	for i := range n {
		e := ifd0 + 2 + 12*i
		if bo.Uint16(tiff[e:]) == tagGPSIFD {
			entry = e
			break
		}
	}
	if entry == 0 {
		return false, nil
	}

	// From here the block is kept whatever the GPS IFD looks like (it may
	// carry Orientation): the IFD0 entry is always removed, and the GPS IFD
	// and its values are zeroed as far as they can be located safely.
	// Regions that leave the block or overlap IFD0 are left alone.
	wipe := func(off, n uint64) {
		if off+n > size || n == 0 || (off < end0 && off+n > ifd0) {
			return
		}
		clear(tiff[off : off+n])
	}
	gps := uint64(bo.Uint32(tiff[entry+8:]))
	if gps+2 <= size {
		m := min(uint64(bo.Uint16(tiff[gps:])), maxIFDCount)
		for i := range m {
			e := gps + 2 + 12*i
			if e+12 > size {
				break
			}
			ts, ok := exifTypeSize(bo.Uint16(tiff[e+2:]))
			if !ok {
				continue
			}
			if total := uint64(ts) * uint64(bo.Uint32(tiff[e+4:])); total > 4 {
				wipe(uint64(bo.Uint32(tiff[e+8:])), total)
			}
		}
		wipe(gps, min(2+12*m+4, size-gps))
	}

	// Drop the IFD0 entry: later entries and the next-IFD pointer move up.
	copy(tiff[entry:], tiff[entry+12:end0])
	bo.PutUint16(tiff[ifd0:], uint16(n-1))
	clear(tiff[end0-12 : end0])
	return true, nil
}
