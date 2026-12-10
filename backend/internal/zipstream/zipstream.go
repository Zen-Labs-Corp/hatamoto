// Package zipstream writes a deterministic, store-only ZIP64 archive whose
// exact length is known from the entry names and sizes alone, and any byte
// range of it, so a download can announce Content-Length and resume with Range.
//
// Every entry has a local header, its data, and a ZIP64 data descriptor, so
// the CRC-32 of an entry is needed only after its data and in the central
// directory. Names are UTF-8 (general purpose bit 11).
package zipstream

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"time"
)

// ErrSizeChanged is returned when an entry yields more or fewer bytes than its
// declared Size. The bytes already written belong to a wrong archive.
var ErrSizeChanged = errors.New("zipstream: entry size changed")

// Entry is one stored file.
type Entry struct {
	Name     string    // UTF-8, no leading slash
	Size     int64     // bytes of data
	Modified time.Time // DOS time (UTC, 2 s resolution), part of the output
	CRC32    uint32    // valid when HasCRC
	HasCRC   bool
}

const (
	sigLocal   = 0x04034b50
	sigDesc    = 0x08074b50
	sigCentral = 0x02014b50
	sigEOCD64  = 0x06064b50
	sigLoc64   = 0x07064b50
	sigEOCD    = 0x06054b50

	flags     = 0x0008 | 0x0800 // data descriptor, UTF-8 names
	zipVer    = 45
	localFix  = 30 + 20 // fixed header + ZIP64 extra
	descLen   = 24
	centralFx = 46 + 28
	eocd64Len = 56
	loc64Len  = 20
	eocdLen   = 22
)

// layout holds the absolute offsets of an archive.
type layout struct {
	local []int64 // start of each local header
	cd    int64   // start of the central directory
	cdLen int64
	total int64
}

func plan(entries []Entry) layout {
	l := layout{local: make([]int64, len(entries))}
	var off int64
	for i, e := range entries {
		l.local[i] = off
		off += localFix + int64(len(e.Name)) + e.Size + descLen
	}
	l.cd = off
	for _, e := range entries {
		l.cdLen += centralFx + int64(len(e.Name))
	}
	l.total = l.cd + l.cdLen + eocd64Len + loc64Len + eocdLen
	return l
}

// Size returns the exact length of the archive of entries.
func Size(entries []Entry) int64 { return plan(entries).total }

func dosTime(t time.Time) (date, tm uint16) {
	t = t.UTC()
	y := t.Year()
	if y < 1980 {
		return 1<<5 | 1, 0 // 1980-01-01 00:00:00
	}
	if y > 2107 {
		y = 2107
	}
	return uint16(y-1980)<<9 | uint16(t.Month())<<5 | uint16(t.Day()),
		uint16(t.Hour())<<11 | uint16(t.Minute())<<5 | uint16(t.Second()/2)
}

func localHeader(e Entry) []byte {
	b := make([]byte, 0, localFix+len(e.Name))
	date, tm := dosTime(e.Modified)
	b = binary.LittleEndian.AppendUint32(b, sigLocal)
	b = binary.LittleEndian.AppendUint16(b, zipVer)
	b = binary.LittleEndian.AppendUint16(b, flags)
	b = binary.LittleEndian.AppendUint16(b, 0) // stored
	b = binary.LittleEndian.AppendUint16(b, tm)
	b = binary.LittleEndian.AppendUint16(b, date)
	b = binary.LittleEndian.AppendUint32(b, 0) // CRC: in the descriptor
	b = binary.LittleEndian.AppendUint32(b, 0xFFFFFFFF)
	b = binary.LittleEndian.AppendUint32(b, 0xFFFFFFFF)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(e.Name)))
	b = binary.LittleEndian.AppendUint16(b, 20)
	b = append(b, e.Name...)
	b = binary.LittleEndian.AppendUint16(b, 1) // ZIP64 extra
	b = binary.LittleEndian.AppendUint16(b, 16)
	b = binary.LittleEndian.AppendUint64(b, uint64(e.Size))
	return binary.LittleEndian.AppendUint64(b, uint64(e.Size))
}

func descriptor(e Entry) []byte {
	b := make([]byte, 0, descLen)
	b = binary.LittleEndian.AppendUint32(b, sigDesc)
	b = binary.LittleEndian.AppendUint32(b, e.CRC32)
	b = binary.LittleEndian.AppendUint64(b, uint64(e.Size))
	return binary.LittleEndian.AppendUint64(b, uint64(e.Size))
}

func centralHeader(e Entry, off int64) []byte {
	b := make([]byte, 0, centralFx+len(e.Name))
	date, tm := dosTime(e.Modified)
	b = binary.LittleEndian.AppendUint32(b, sigCentral)
	b = binary.LittleEndian.AppendUint16(b, zipVer) // made by
	b = binary.LittleEndian.AppendUint16(b, zipVer) // needed
	b = binary.LittleEndian.AppendUint16(b, flags)
	b = binary.LittleEndian.AppendUint16(b, 0)
	b = binary.LittleEndian.AppendUint16(b, tm)
	b = binary.LittleEndian.AppendUint16(b, date)
	b = binary.LittleEndian.AppendUint32(b, e.CRC32)
	b = binary.LittleEndian.AppendUint32(b, 0xFFFFFFFF)
	b = binary.LittleEndian.AppendUint32(b, 0xFFFFFFFF)
	b = binary.LittleEndian.AppendUint16(b, uint16(len(e.Name)))
	b = binary.LittleEndian.AppendUint16(b, 28)
	b = binary.LittleEndian.AppendUint16(b, 0) // comment
	b = binary.LittleEndian.AppendUint16(b, 0) // disk
	b = binary.LittleEndian.AppendUint16(b, 0) // internal attributes
	b = binary.LittleEndian.AppendUint32(b, 0) // external attributes
	b = binary.LittleEndian.AppendUint32(b, 0xFFFFFFFF)
	b = append(b, e.Name...)
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint16(b, 24)
	b = binary.LittleEndian.AppendUint64(b, uint64(e.Size))
	b = binary.LittleEndian.AppendUint64(b, uint64(e.Size))
	return binary.LittleEndian.AppendUint64(b, uint64(off))
}

func trailer(n int, l layout) []byte {
	b := make([]byte, 0, eocd64Len+loc64Len+eocdLen)
	b = binary.LittleEndian.AppendUint32(b, sigEOCD64)
	b = binary.LittleEndian.AppendUint64(b, 44)
	b = binary.LittleEndian.AppendUint16(b, zipVer)
	b = binary.LittleEndian.AppendUint16(b, zipVer)
	b = binary.LittleEndian.AppendUint32(b, 0)
	b = binary.LittleEndian.AppendUint32(b, 0)
	b = binary.LittleEndian.AppendUint64(b, uint64(n))
	b = binary.LittleEndian.AppendUint64(b, uint64(n))
	b = binary.LittleEndian.AppendUint64(b, uint64(l.cdLen))
	b = binary.LittleEndian.AppendUint64(b, uint64(l.cd))
	b = binary.LittleEndian.AppendUint32(b, sigLoc64)
	b = binary.LittleEndian.AppendUint32(b, 0)
	b = binary.LittleEndian.AppendUint64(b, uint64(l.cd+l.cdLen))
	b = binary.LittleEndian.AppendUint32(b, 1)
	b = binary.LittleEndian.AppendUint32(b, sigEOCD)
	b = binary.LittleEndian.AppendUint16(b, 0)
	b = binary.LittleEndian.AppendUint16(b, 0)
	b = binary.LittleEndian.AppendUint16(b, 0xFFFF)
	b = binary.LittleEndian.AppendUint16(b, 0xFFFF)
	b = binary.LittleEndian.AppendUint32(b, 0xFFFFFFFF)
	b = binary.LittleEndian.AppendUint32(b, 0xFFFFFFFF)
	return binary.LittleEndian.AppendUint16(b, 0)
}

// ranger writes the part of an archive that lies in [start, end].
type ranger struct {
	ctx        context.Context
	w          io.Writer
	start, end int64
	entries    []Entry
	open       func(ctx context.Context, i int, off int64) (io.ReadCloser, error)
	crc        func(ctx context.Context, i int) (uint32, error)
}

// overlaps reports whether [at, at+n) meets the range.
func (r *ranger) overlaps(at, n int64) bool { return n > 0 && at <= r.end && at+n > r.start }

// put writes the part of b, which starts at archive offset at, inside the range.
func (r *ranger) put(at int64, b []byte) error {
	lo, hi := max(at, r.start), min(at+int64(len(b))-1, r.end)
	if lo > hi {
		return nil
	}
	_, err := r.w.Write(b[lo-at : hi-at+1])
	return err
}

// ensureCRC makes entries[i].CRC32 valid, reading the entry through crc.
func (r *ranger) ensureCRC(i int) error {
	e := &r.entries[i]
	if e.HasCRC {
		return nil
	}
	if e.Size == 0 {
		e.CRC32, e.HasCRC = 0, true
		return nil
	}
	if r.crc == nil {
		return fmt.Errorf("zipstream: no CRC for entry %d", i)
	}
	c, err := r.crc(r.ctx, i)
	if err != nil {
		return err
	}
	e.CRC32, e.HasCRC = c, true
	return nil
}

// data writes the data of entry i, which starts at archive offset at.
func (r *ranger) data(i int, at int64) error {
	e := &r.entries[i]
	lo, hi := max(at, r.start), min(at+e.Size-1, r.end)
	whole := lo == at && hi == at+e.Size-1
	rc, err := r.open(r.ctx, i, lo-at)
	if err != nil {
		return err
	}
	defer rc.Close()
	dst := r.w
	h := crc32.NewIEEE()
	if whole && !e.HasCRC {
		dst = io.MultiWriter(r.w, h)
	}
	if _, err := io.CopyN(dst, rc, hi-lo+1); err != nil {
		if errors.Is(err, io.EOF) {
			return ErrSizeChanged
		}
		return err
	}
	if hi == at+e.Size-1 { // the reader must end where the entry does
		var one [1]byte
		if n, _ := rc.Read(one[:]); n > 0 {
			return ErrSizeChanged
		}
	}
	if whole && !e.HasCRC {
		e.CRC32, e.HasCRC = h.Sum32(), true
	}
	return nil
}

// WriteRange writes bytes [start, end] (inclusive) of the archive of entries.
// open(i, off) yields the data of entry i from byte off. crc(i) is called for
// an entry whose CRC is unknown and whose data this call does not stream
// whole; CRCs computed either way are written back into entries[i].
func WriteRange(ctx context.Context, w io.Writer, entries []Entry, start, end int64,
	open func(ctx context.Context, i int, off int64) (io.ReadCloser, error),
	crc func(ctx context.Context, i int) (uint32, error)) error {
	l := plan(entries)
	if start < 0 || end < start || end >= l.total {
		return fmt.Errorf("zipstream: range %d-%d outside archive of %d bytes", start, end, l.total)
	}
	r := &ranger{ctx: ctx, w: w, start: start, end: end, entries: entries, open: open, crc: crc}
	for i := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		e := entries[i]
		at := l.local[i]
		span := localFix + int64(len(e.Name)) + e.Size + descLen
		if !r.overlaps(at, span) {
			continue
		}
		if err := r.put(at, localHeader(e)); err != nil {
			return err
		}
		dataAt := at + localFix + int64(len(e.Name))
		if r.overlaps(dataAt, e.Size) {
			if err := r.data(i, dataAt); err != nil {
				return err
			}
		}
		descAt := dataAt + e.Size
		if r.overlaps(descAt, descLen) {
			if err := r.ensureCRC(i); err != nil {
				return err
			}
			if err := r.put(descAt, descriptor(entries[i])); err != nil {
				return err
			}
		}
	}
	at := l.cd
	for i := range entries {
		n := centralFx + int64(len(entries[i].Name))
		if r.overlaps(at, n) {
			if err := r.ensureCRC(i); err != nil {
				return err
			}
			if err := r.put(at, centralHeader(entries[i], l.local[i])); err != nil {
				return err
			}
		}
		at += n
	}
	return r.put(l.cd+l.cdLen, trailer(len(entries), l))
}
