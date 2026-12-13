//go:build linux

package securityscan

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"io"
)

// preflightZIPDirectory bounds central-directory bytes and the actual number
// of entries before archive/zip allocates its per-entry metadata. This narrow
// profile requires a single disk, no archive comment and contiguous directory.
// It supports the ordinary ZIP64 terminator needed by large advisory corpora.
func preflightZIPDirectory(ctx context.Context, r io.ReaderAt, size int64, maxRecords int) error {
	bad := errors.New("invalid or oversized ZIP central directory")
	if size < 22 || maxRecords <= 0 || maxRecords > 500000 {
		return bad
	}
	var end [22]byte
	endOffset := size - 22
	if _, e := r.ReadAt(end[:], endOffset); e != nil {
		return bad
	}
	le := binary.LittleEndian
	if le.Uint32(end[:4]) != 0x06054b50 || le.Uint16(end[4:6]) != 0 || le.Uint16(end[6:8]) != 0 || le.Uint16(end[20:]) != 0 {
		return bad
	}
	countOnDisk := uint64(le.Uint16(end[8:10]))
	count := uint64(le.Uint16(end[10:12]))
	length := uint64(le.Uint32(end[12:16]))
	offset := uint64(le.Uint32(end[16:20]))
	directoryEnd := uint64(endOffset)
	if countOnDisk == 65535 || count == 65535 || length == 0xffffffff || offset == 0xffffffff {
		if endOffset < 76 {
			return bad
		}
		var locator [20]byte
		if _, e := r.ReadAt(locator[:], endOffset-20); e != nil {
			return bad
		}
		if le.Uint32(locator[:4]) != 0x07064b50 || le.Uint32(locator[4:8]) != 0 || le.Uint32(locator[16:20]) != 1 {
			return bad
		}
		zoff := le.Uint64(locator[8:16])
		if zoff != uint64(endOffset-76) {
			return bad
		}
		var z [56]byte
		if _, e := r.ReadAt(z[:], int64(zoff)); e != nil {
			return bad
		}
		if le.Uint32(z[:4]) != 0x06064b50 || le.Uint64(z[4:12]) != 44 || le.Uint32(z[16:20]) != 0 || le.Uint32(z[20:24]) != 0 {
			return bad
		}
		zd, zc, zl, zo := le.Uint64(z[24:32]), le.Uint64(z[32:40]), le.Uint64(z[40:48]), le.Uint64(z[48:56])
		if (countOnDisk != 65535 && countOnDisk != zd) || (count != 65535 && count != zc) || (length != 0xffffffff && length != zl) || (offset != 0xffffffff && offset != zo) {
			return bad
		}
		countOnDisk, count, length, offset = zd, zc, zl, zo
		directoryEnd = zoff
	}
	if count == 0 || countOnDisk != count || count > uint64(maxRecords) || length > 64<<20 || offset > directoryEnd || length != directoryEnd-offset || length < count*46 {
		return bad
	}
	stream := bufio.NewReader(io.NewSectionReader(r, int64(offset), int64(length)))
	var header [46]byte
	remaining := length
	var actual uint64
	for remaining > 0 {
		if e := ctx.Err(); e != nil {
			return e
		}
		if remaining < 46 || actual >= count {
			return bad
		}
		if _, e := io.ReadFull(stream, header[:]); e != nil || le.Uint32(header[:4]) != 0x02014b50 {
			return bad
		}
		name := uint64(le.Uint16(header[28:30]))
		extra := uint64(le.Uint16(header[30:32]))
		comment := uint64(le.Uint16(header[32:34]))
		skip := name + extra + comment
		if name == 0 || skip > 8192 || skip > remaining-46 || le.Uint16(header[34:36]) != 0 {
			return bad
		}
		if _, e := io.CopyN(io.Discard, stream, int64(skip)); e != nil {
			return bad
		}
		remaining -= 46 + skip
		actual++
	}
	if actual != count {
		return bad
	}
	return nil
}
