//go:build linux

package securityscan

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"testing"
)

func TestZIPDirectoryPreflight(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range []string{"a.json", "b.json"} {
		f, e := w.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.Write([]byte("{}")); e != nil {
			t.Fatal(e)
		}
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	raw := buf.Bytes()
	if e := preflightZIPDirectory(context.Background(), bytes.NewReader(raw), int64(len(raw)), 2); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		name   string
		limit  int
		mutate func([]byte)
	}{{"actual over count", 1, func([]byte) {}}, {"false declared count", 1, func(b []byte) {
		binary.LittleEndian.PutUint16(b[len(b)-14:], 1)
		binary.LittleEndian.PutUint16(b[len(b)-12:], 1)
	}}, {"invalid central size", 2, func(b []byte) { binary.LittleEndian.PutUint32(b[len(b)-10:], 0) }}, {"invalid central header", 2, func(b []byte) { offset := binary.LittleEndian.Uint32(b[len(b)-6:]); b[offset] = 0 }}} {
		t.Run(tc.name, func(t *testing.T) {
			b := append([]byte(nil), raw...)
			tc.mutate(b)
			if e := preflightZIPDirectory(context.Background(), bytes.NewReader(b), int64(len(b)), tc.limit); e == nil {
				t.Fatal("unbounded or invalid directory admitted")
			}
		})
	}
}

func TestZIP64DirectoryPreflight(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i < 65536; i++ {
		if _, e := z.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%d.json", i), Method: zip.Store}); e != nil {
			t.Fatal(e)
		}
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	if e := preflightZIPDirectory(context.Background(), bytes.NewReader(b.Bytes()), int64(b.Len()), 65536); e != nil {
		t.Fatal(e)
	}
	if e := preflightZIPDirectory(context.Background(), bytes.NewReader(b.Bytes()), int64(b.Len()), 65535); e == nil {
		t.Fatal("ZIP64 count bypass")
	}
}

func TestZIPLocalLayoutPreflight(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, name := range []string{"a.json", "b.json"} {
		f, e := z.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.Write([]byte("{}")); e != nil {
			t.Fatal(e)
		}
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	raw := b.Bytes()
	c := int(binary.LittleEndian.Uint32(raw[len(raw)-6:]))
	second := c + 46 + int(binary.LittleEndian.Uint16(raw[c+28:])) + int(binary.LittleEndian.Uint16(raw[c+30:])) + int(binary.LittleEndian.Uint16(raw[c+32:]))
	for _, tc := range []struct {
		name   string
		mutate func([]byte)
	}{
		{"local signature", func(x []byte) { x[0] = 0 }},
		{"local name", func(x []byte) { x[30] = 'x' }},
		{"local method", func(x []byte) { binary.LittleEndian.PutUint16(x[8:], 0) }},
		{"duplicate local offset", func(x []byte) { binary.LittleEndian.PutUint32(x[second+42:], 0) }},
		{"compressed extent", func(x []byte) { binary.LittleEndian.PutUint32(x[c+20:], uint32(c)) }},
		{"descriptor CRC", func(x []byte) {
			off := 30 + int(binary.LittleEndian.Uint16(x[26:])) + int(binary.LittleEndian.Uint16(x[28:])) + int(binary.LittleEndian.Uint32(x[c+20:]))
			x[off+4] ^= 1
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := append([]byte(nil), raw...)
			tc.mutate(x)
			if e := preflightZIPDirectory(context.Background(), bytes.NewReader(x), int64(len(x)), 2); e == nil {
				t.Fatal("invalid local ZIP layout accepted")
			}
		})
	}
}

// Diagnostic only: structural preflight of the quarantined exact upstream
// research archive; does not authorize its advisory semantics or execution.
func TestZIPUpstreamResearchLayout(t *testing.T) {
	name := os.Getenv("DEVPLANE_OSV_RESEARCH_ZIP")
	if name == "" {
		t.Skip("requires retained research archive")
	}
	f, e := os.Open(name)
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = f.Close() }()
	st, e := f.Stat()
	if e != nil {
		t.Fatal(e)
	}
	if st.Size() != 223354081 {
		t.Fatal("unexpected research archive size")
	}
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		t.Fatal(e)
	}
	if hex.EncodeToString(h.Sum(nil)) != "fcbba5266e723f6a842076e954416dd2994909a1a3617ebbba63eff39616dea4" {
		t.Fatal("unexpected research archive digest")
	}
	if e = preflightZIPDirectory(context.Background(), f, st.Size(), 233656); e != nil {
		t.Fatal(e)
	}
}

func TestZIPStoreSizeConsistency(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	raw := []byte("{}")
	w, e := z.CreateRaw(&zip.FileHeader{Name: "a.json", Method: zip.Store, CRC32: crc32.ChecksumIEEE(raw), CompressedSize64: 2, UncompressedSize64: 3})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = w.Write(raw); e != nil {
		t.Fatal(e)
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	if e = preflightZIPDirectory(context.Background(), bytes.NewReader(b.Bytes()), int64(b.Len()), 1); e == nil {
		t.Fatal("inconsistent Store size admitted")
	}
}
func TestZIPExactExtentPartition(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for range 2 {
		w, e := z.Create("same.json")
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write([]byte("{}")); e != nil {
			t.Fatal(e)
		}
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	raw := b.Bytes()
	if e := preflightZIPDirectory(context.Background(), bytes.NewReader(raw), int64(len(raw)), 2); e != nil {
		t.Fatalf("baseline rejected: %v", e)
	}
	c := int(binary.LittleEndian.Uint32(raw[len(raw)-6:]))
	second := c + 46 + int(binary.LittleEndian.Uint16(raw[c+28:]))
	x := bytes.Clone(raw)
	binary.LittleEndian.PutUint32(x[second+42:], 0)
	if e := preflightZIPDirectory(context.Background(), bytes.NewReader(x), int64(len(x)), 2); e == nil || e.Error() != "ZIP local extents overlap or leave gaps" {
		t.Fatalf("expected extent partition rejection: %v", e)
	}
	// Insert a one-byte gap immediately before the directory; all member headers and extents remain internally valid.
	gap := append(bytes.Clone(raw[:c]), 0)
	gap = append(gap, raw[c:]...)
	binary.LittleEndian.PutUint32(gap[len(gap)-6:], uint32(c+1))
	if e := preflightZIPDirectory(context.Background(), bytes.NewReader(gap), int64(len(gap)), 2); e == nil || e.Error() != "ZIP local extents do not cover data region" {
		t.Fatalf("expected data-region coverage rejection: %v", e)
	}
}

type cancelZIPReader struct {
	io.ReaderAt
	offset int64
	cancel context.CancelFunc
}

func (r cancelZIPReader) ReadAt(p []byte, off int64) (int, error) {
	n, e := r.ReaderAt.ReadAt(p, off)
	if off == r.offset {
		r.cancel()
	}
	return n, e
}
func TestZIPCancelDuringFinalDescriptor(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, e := z.Create("a.json")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = w.Write([]byte("{}")); e != nil {
		t.Fatal(e)
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	raw := b.Bytes()
	c := int(binary.LittleEndian.Uint32(raw[len(raw)-6:]))
	off := int64(30 + int(binary.LittleEndian.Uint16(raw[26:])) + int(binary.LittleEndian.Uint16(raw[28:])) + int(binary.LittleEndian.Uint32(raw[c+20:])))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if e = preflightZIPDirectory(ctx, cancelZIPReader{bytes.NewReader(raw), off, cancel}, int64(len(raw)), 1); !errors.Is(e, context.Canceled) {
		t.Fatalf("expected final cancellation: %v", e)
	}
}

// Research-only integrity assessment: every declared compressed extent must
// decode exactly once with the expected CRC. Never returns an admission pin.
func TestZIPUpstreamResearchPayloadIntegrity(t *testing.T) {
	name := os.Getenv("DEVPLANE_OSV_RESEARCH_ZIP")
	if name == "" {
		t.Skip("requires retained research archive")
	}
	f, e := os.Open(name)
	if e != nil {
		t.Fatal(e)
	}
	defer func() { _ = f.Close() }()
	st, e := f.Stat()
	if e != nil {
		t.Fatal(e)
	}
	if st.Size() != 223354081 {
		t.Fatal("unexpected archive size")
	}
	h := sha256.New()
	if _, e = io.Copy(h, f); e != nil {
		t.Fatal(e)
	}
	if hex.EncodeToString(h.Sum(nil)) != "fcbba5266e723f6a842076e954416dd2994909a1a3617ebbba63eff39616dea4" {
		t.Fatal("unexpected archive digest")
	}
	ctx := context.Background()
	if e = preflightZIPDirectory(ctx, f, st.Size(), 233656); e != nil {
		t.Fatal(e)
	}
	z, e := zip.NewReader(f, st.Size())
	if e != nil {
		t.Fatal(e)
	}
	if len(z.File) != 233656 {
		t.Fatal("unexpected member count")
	}
	var total int64
	for _, entry := range z.File {
		data, e := readVerifiedOSVMember(ctx, entry)
		if e != nil {
			t.Fatalf("member %s: %v", entry.Name, e)
		}
		total += int64(len(data))
		if total > 396645546 {
			t.Fatal("expansion exceeded research bound")
		}
	}
	if total != 396645546 {
		t.Fatalf("unexpected total %d", total)
	}
	t.Logf("validated %d complete member payloads, %d bytes", len(z.File), total)
}
