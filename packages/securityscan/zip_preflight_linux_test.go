//go:build linux

package securityscan

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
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
