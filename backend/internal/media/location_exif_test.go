package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

// testEXIF builds a TIFF with IFD0: Orientation=6 (SHORT), Make (ASCII, out of
// line), Copyright (ASCII, out of line), and when gps: 0x8825 -> GPS IFD
// {GPSLatitudeRef "N", GPSLatitude 3 RATIONAL out of line}. Returns the bytes
// and the latitude payload.
func testEXIF(t *testing.T, bigEndian, gps bool) (tiff []byte, latBytes []byte) {
	t.Helper()
	var bo binary.ByteOrder = binary.LittleEndian
	hdr := "II"
	if bigEndian {
		bo, hdr = binary.BigEndian, "MM"
	}
	make_ := []byte("TestCamera\x00")
	copyr := []byte("Some Author\x00")
	n := 3
	if gps {
		n = 4
	}
	ifd0Len := 2 + 12*n + 4
	makeOff := 8 + ifd0Len
	copyOff := makeOff + len(make_)
	gpsOff := copyOff + len(copyr)
	latOff := gpsOff + 2 + 12*2 + 4

	buf := make([]byte, latOff+24)
	copy(buf, hdr)
	bo.PutUint16(buf[2:], 42)
	bo.PutUint32(buf[4:], 8)
	bo.PutUint16(buf[8:], uint16(n))
	put := func(at int, tag, typ uint16, count uint32, val uint32) {
		bo.PutUint16(buf[at:], tag)
		bo.PutUint16(buf[at+2:], typ)
		bo.PutUint32(buf[at+4:], count)
		bo.PutUint32(buf[at+8:], val)
	}
	e := 10
	put(e, 0x010f, 2, uint32(len(make_)), uint32(makeOff))
	e += 12
	put(e, 0x0112, 3, 1, 0)
	bo.PutUint16(buf[e+8:], 6)
	e += 12
	put(e, 0x8298, 2, uint32(len(copyr)), uint32(copyOff))
	e += 12
	if gps {
		put(e, tagGPSIFD, 4, 1, uint32(gpsOff))
	}
	copy(buf[makeOff:], make_)
	copy(buf[copyOff:], copyr)
	if gps {
		bo.PutUint16(buf[gpsOff:], 2)
		put(gpsOff+2, 1, 2, 2, 0)
		copy(buf[gpsOff+2+8:], "N\x00")
		put(gpsOff+2+12, 2, 5, 3, uint32(latOff))
		rat := [][2]uint32{{52, 1}, {31, 1}, {1234, 100}}
		for i, r := range rat {
			bo.PutUint32(buf[latOff+8*i:], r[0])
			bo.PutUint32(buf[latOff+8*i+4:], r[1])
		}
		latBytes = append([]byte(nil), buf[latOff:latOff+24]...)
	}
	return buf, latBytes
}

// exifTag reads tag from IFD0 of tiff: value bytes (inline or out of line), found.
func exifTag(t *testing.T, tiff []byte, tag uint16) ([]byte, bool) {
	t.Helper()
	var bo binary.ByteOrder = binary.LittleEndian
	if string(tiff[:2]) == "MM" {
		bo = binary.BigEndian
	}
	ifd0 := int(bo.Uint32(tiff[4:]))
	n := int(bo.Uint16(tiff[ifd0:]))
	for i := range n {
		e := ifd0 + 2 + 12*i
		if bo.Uint16(tiff[e:]) != tag {
			continue
		}
		ts, _ := exifTypeSize(bo.Uint16(tiff[e+2:]))
		total := ts * int(bo.Uint32(tiff[e+4:]))
		if total <= 4 {
			return tiff[e+8 : e+8+total], true
		}
		off := int(bo.Uint32(tiff[e+8:]))
		return tiff[off : off+total], true
	}
	return nil, false
}

func TestScrubGPS(t *testing.T) {
	for _, big := range []bool{false, true} {
		tiff, lat := testEXIF(t, big, true)
		origLen := len(tiff)
		changed, err := scrubGPS(tiff)
		if err != nil || !changed {
			t.Fatalf("big=%v: changed=%v err=%v", big, changed, err)
		}
		if len(tiff) != origLen {
			t.Fatalf("length changed")
		}
		if _, ok := exifTag(t, tiff, tagGPSIFD); ok {
			t.Error("GPS pointer still present")
		}
		if bytes.Contains(tiff, lat) {
			t.Error("latitude bytes still present")
		}
		if v, ok := exifTag(t, tiff, 0x0112); !ok || (big && binary.BigEndian.Uint16(v) != 6) || (!big && binary.LittleEndian.Uint16(v) != 6) {
			t.Errorf("orientation lost: %v %v", v, ok)
		}
		if v, _ := exifTag(t, tiff, 0x010f); string(v) != "TestCamera\x00" {
			t.Errorf("make = %q", v)
		}
		if v, _ := exifTag(t, tiff, 0x8298); string(v) != "Some Author\x00" {
			t.Errorf("copyright = %q", v)
		}
		changed, err = scrubGPS(tiff)
		if err != nil || changed {
			t.Errorf("second pass: changed=%v err=%v", changed, err)
		}
	}
}

func TestScrubGPSNoGPS(t *testing.T) {
	tiff, _ := testEXIF(t, false, false)
	orig := append([]byte(nil), tiff...)
	changed, err := scrubGPS(tiff)
	if err != nil || changed || !bytes.Equal(tiff, orig) {
		t.Fatalf("changed=%v err=%v equal=%v", changed, err, bytes.Equal(tiff, orig))
	}
}

func TestScrubGPSMalformed(t *testing.T) {
	good, _ := testEXIF(t, false, true)
	cases := map[string][]byte{
		"short":     good[:6],
		"bad order": append([]byte("XX"), good[2:]...),
		"bad magic": append(append([]byte("II"), 0, 0), good[4:]...),
		"ifd0 oob":  append(append([]byte(nil), good[:4]...), 0xff, 0xff, 0, 0),
		"truncated": good[:30],
		"huge count": func() []byte {
			b := append([]byte(nil), good...)
			binary.LittleEndian.PutUint16(b[8:], 0xffff)
			return b
		}(),
	}
	for name, in := range cases {
		in = append([]byte(nil), in...)
		if _, err := scrubGPS(in); !errors.Is(err, errBadEXIF) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// A GPS IFD that fails validation must not cost the block its Orientation:
// the GPS pointer is removed and the rest is kept.
func TestScrubGPSDamagedKeepsOrientation(t *testing.T) {
	good, _ := testEXIF(t, false, true)
	gps := 8 + 2 + 12*4 + 4 + len("TestCamera\x00") + len("Some Author\x00")
	cases := map[string]func([]byte) []byte{
		"no next-IFD word": func(b []byte) []byte { return b[:gps+2+24] },
		"gps ifd cut":      func(b []byte) []byte { return b[:gps+10] },
		"unknown type": func(b []byte) []byte {
			binary.LittleEndian.PutUint16(b[gps+2+2:], 99)
			return b
		},
		"value offset out of range": func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b[gps+2+12+8:], 0xfffffff0)
			return b
		},
		"gps offset out of range": func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b[10+3*12+8:], 0xfffffff0)
			return b
		},
	}
	for name, mod := range cases {
		t.Run(name, func(t *testing.T) {
			tiff := mod(append([]byte(nil), good...))
			changed, err := scrubGPS(tiff)
			if err != nil || !changed {
				t.Fatalf("changed=%v err=%v", changed, err)
			}
			if _, ok := exifTag(t, tiff, tagGPSIFD); ok {
				t.Error("GPS pointer kept")
			}
			if v, ok := exifTag(t, tiff, 0x0112); !ok || v[0] != 6 {
				t.Errorf("Orientation lost: %v %v", v, ok)
			}
			if _, ok := exifTag(t, tiff, 0x010f); !ok {
				t.Error("Make lost")
			}
		})
	}
}

func FuzzScrubGPS(f *testing.F) {
	t := &testing.T{}
	a, _ := testEXIF(t, false, true)
	b, _ := testEXIF(t, true, true)
	f.Add(a)
	f.Add(b)
	f.Fuzz(func(t *testing.T, in []byte) {
		n := len(in)
		_, _ = scrubGPS(in)
		if len(in) != n {
			t.Fatal("length changed")
		}
	})
}
