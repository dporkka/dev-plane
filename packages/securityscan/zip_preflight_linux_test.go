//go:build linux

package securityscan

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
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
