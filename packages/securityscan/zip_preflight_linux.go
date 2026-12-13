//go:build linux

package securityscan

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"sort"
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
	type extent struct{ start, end uint64 }
	extents := make([]extent, 0, int(count))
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
		// Per-member ZIP64 sizes/offsets are unnecessary within the bounded
		// snapshot profile. Reject them and unknown flags rather than guessing.
		flags := le.Uint16(header[8:10])
		method := le.Uint16(header[10:12])
		crc := le.Uint32(header[16:20])
		compressed := uint64(le.Uint32(header[20:24]))
		expanded := le.Uint32(header[24:28])
		local := uint64(le.Uint32(header[42:46]))
		if flags & ^uint16(0x0808) != 0 || (method != 0 && method != 8) || compressed == 0xffffffff || expanded == 0xffffffff || local == 0xffffffff || local > offset || offset-local < 30 || extra != 0 || comment != 0 || (method == 0 && compressed != uint64(expanded)) {
			return bad
		}
		metadata := make([]byte, int(skip))
		if _, e := io.ReadFull(stream, metadata); e != nil {
			return bad
		}
		var lh [30]byte
		if _, e := r.ReadAt(lh[:], int64(local)); e != nil {
			return bad
		}
		if le.Uint32(lh[:4]) != 0x04034b50 || le.Uint16(lh[6:8]) != flags || le.Uint16(lh[8:10]) != method || uint64(le.Uint16(lh[26:28])) != name || le.Uint16(lh[28:30]) != 0 {
			return bad
		}
		if name > offset-local-30 {
			return bad
		}
		localName := make([]byte, int(name))
		if _, e := r.ReadAt(localName, int64(local+30)); e != nil || !bytes.Equal(localName, metadata[:name]) {
			return bad
		}
		dataStart := local + 30 + name
		if compressed > offset-dataStart {
			return bad
		}
		dataEnd := dataStart + compressed
		end := dataEnd
		localCRC, localCompressed, localExpanded := le.Uint32(lh[14:18]), le.Uint32(lh[18:22]), le.Uint32(lh[22:26])
		if flags&8 == 0 {
			if localCRC != crc || uint64(localCompressed) != compressed || localExpanded != expanded {
				return bad
			}
		} else {
			if (localCRC != 0 && localCRC != crc) || (localCompressed != 0 && uint64(localCompressed) != compressed) || (localExpanded != 0 && localExpanded != expanded) || offset-dataEnd < 16 {
				return bad
			}
			// The supported descriptor profile requires the explicit signature.
			var dd [16]byte
			if _, e := r.ReadAt(dd[:], int64(dataEnd)); e != nil || le.Uint32(dd[:4]) != 0x08074b50 || le.Uint32(dd[4:8]) != crc || uint64(le.Uint32(dd[8:12])) != compressed || le.Uint32(dd[12:16]) != expanded {
				return bad
			}
			end += 16
		}
		extents = append(extents, extent{local, end})
		remaining -= 46 + skip
		actual++
	}
	sort.Slice(extents, func(i, j int) bool { return extents[i].start < extents[j].start })
	var next uint64
	for _, e := range extents {
		if e.start != next || e.end <= e.start {
			return errors.New("ZIP local extents overlap or leave gaps")
		}
		next = e.end
	}
	if next != offset {
		return errors.New("ZIP local extents do not cover data region")
	}
	if actual != count {
		return bad
	}
	return ctx.Err()
}
