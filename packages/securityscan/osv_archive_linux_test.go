//go:build linux

package securityscan

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"hash/crc32"
	"strings"
	"testing"
)

func TestOSVDatabaseReadsEveryMember(t *testing.T) {
	for _, tc := range []struct {
		name, member, body string
		ok                 bool
	}{
		{"valid", "TEST-1.json", `{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"example"},"versions":["1.0.0"]}]}`, true},
		{"invalid JSON", "TEST-1.json", `{broken`, false},
		{"missing match", "TEST-1.json", `{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"example"}}]}`, false},
		{"invalid match", "TEST-1.json", `{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"example"},"versions":["garbage"]}]}`, false},
		{"wrong advisory URL", "TEST-1.json", `{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"example","purl":"pkg:npm/other"},"versions":["1.0.0"]}]}`, false},
		{"encoded advisory scheme", "TEST-1.json", `{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"example","purl":"pkg%3Anpm%2Fexample"},"versions":["1.0.0"]}]}`, false},
		{"encoded advisory namespace delimiter", "TEST-1.json", `{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"@scope/pkg","purl":"pkg:npm/%40scope%2Fpkg"},"versions":["1.0.0"]}]}`, false},
		{"scoped advisory", "TEST-1.json", `{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"@scope/pkg","purl":"pkg:npm/%40scope/pkg"},"versions":["1.0.0"]}]}`, true},
		{"multiple range objects", "TEST-1.json", `{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"example"},"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"2.0.0"}]},{"type":"SEMVER","events":[{"introduced":"1.0.0"},{"fixed":"3.0.0"}]}]}]}`, false},
		{"reversed range", "TEST-1.json", `{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"example"},"ranges":[{"type":"SEMVER","events":[{"introduced":"2.0.0"},{"fixed":"1.0.0"}]}]}]}`, false},
		{"invalid prerelease", "TEST-1.json", `{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"example"},"versions":["1.0.0-01"]}]}`, false},
		{"withdrawn null", "TEST-1.json", `{"id":"TEST-1","withdrawn":null,"affected":[{"package":{"ecosystem":"npm","name":"example"},"versions":["1.0.0"]}]}`, false},
		{"withdrawn", "TEST-1.json", `{"id":"TEST-1","withdrawn":"2026-01-01T00:00:00Z","affected":[{"package":{"ecosystem":"npm","name":"example"},"versions":["1.0.0"]}]}`, false},
		{"wrong identity", "TEST-1.json", `{"id":"TEST-2"}`, false},
		{"wrong ecosystem", "TEST-1.json", `{"id":"TEST-1","affected":[{"package":{"ecosystem":"PyPI","name":"example"}}]}`, false},
		{"backslash", "nested\\TEST-1.json", `{"id":"TEST-1"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			z := zip.NewWriter(&b)
			w, e := z.Create(tc.member)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = w.Write([]byte(tc.body)); e != nil {
				t.Fatal(e)
			}
			if e = z.Close(); e != nil {
				t.Fatal(e)
			}
			if e = validateOSVDatabase(b.Bytes()); (e == nil) != tc.ok {
				t.Fatalf("unexpected archive verdict: %v", e)
			}
		})
	}
}
func TestOSVMetadataContradictions(t *testing.T) {
	clean := `{"results":[{"source":{"path":"/input/package-lock.json","type":"lockfile"},"packages":[{"package":{"name":"example","version":"1.0.0","ecosystem":"npm"}}]}]}`
	expected := []OSVPackage{{Name: "example", Version: "1.0.0"}}
	for _, field := range []string{`"purl":"pkg:npm/other@1.0.0"`, `"purl":null`, `"purl":"pkg:npm/example@2.0.0"`} {
		r := strings.Replace(clean, `"ecosystem":"npm"`, `"ecosystem":"npm",`+field, 1)
		if _, e := parseOSVNPMReport(0, []byte(r), expected); e == nil {
			t.Fatal("contradictory purl admitted")
		}
	}
	r := strings.Replace(clean, `"ecosystem":"npm"}}`, `"ecosystem":"npm"},"dependency_groups":{}}`, 1)
	if _, e := parseOSVNPMReport(0, []byte(r), expected); e == nil {
		t.Fatal("malformed dependency groups admitted")
	}
}

func TestOSVCorruptArchiveRejected(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, e := z.CreateHeader(&zip.FileHeader{Name: "TEST-1.json", Method: zip.Store})
	if e != nil {
		t.Fatal(e)
	}
	body := []byte(`{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"example"},"versions":["1.0.0"]}]}`)
	if _, e = w.Write(body); e != nil {
		t.Fatal(e)
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	raw := b.Bytes()
	if e = validateOSVDatabase(raw); e != nil {
		t.Fatal(e)
	}
	if _, _, e = validateOSVArchive(context.Background(), bytes.NewReader(raw), int64(len(raw)), 1, uint64(len(body)-1)); e == nil {
		t.Fatal("expansion limit bypass")
	}
	corrupt := append([]byte(nil), raw...)
	i := bytes.Index(corrupt, body)
	if i < 0 {
		t.Fatal("fixture missing stored member")
	}
	corrupt[i+len(body)-1] = ' '
	if e = validateOSVDatabase(corrupt); e == nil {
		t.Fatal("corrupt stored member admitted")
	}
	if e = validateOSVDatabase(raw[:len(raw)-1]); e == nil {
		t.Fatal("truncated archive admitted")
	}
}

// The ZIP reader may skip CRC comparison for non-descriptor entries when
// the stored CRC is zero. Explicit comparison must reject those bytes.
func TestOSVZeroCRCWithoutDescriptor(t *testing.T) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	body := []byte(`{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"example"},"versions":["1.0.0"]}]}`)
	f := &zip.FileHeader{Name: "TEST-1.json", Method: zip.Store, CompressedSize64: uint64(len(body)), UncompressedSize64: uint64(len(body))}
	w, e := z.CreateRaw(f)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = w.Write(body); e != nil {
		t.Fatal(e)
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	raw := b.Bytes()
	if binary.LittleEndian.Uint16(raw[6:8])&8 != 0 {
		t.Fatal("fixture unexpectedly uses descriptor")
	}
	if e = validateOSVDatabase(raw); e == nil {
		t.Fatal("zero CRC mismatch admitted")
	}
}

func TestOSVSeverityExactBounds(t *testing.T) {
	for _, tc := range []struct {
		v  string
		ok bool
	}{{"0", true}, {"7.5", true}, {"10.000", true}, {"10.0000000000000001", false}, {"-0.0000000000000000000001", false}, {"NaN", false}, {"1e1", false}, {"", false}} {
		if validOSVSeverity(tc.v) != tc.ok {
			t.Fatalf("severity %q: expected %v", tc.v, tc.ok)
		}
	}
}

func TestOSVDeflateTrailingBytes(t *testing.T) {
	body := []byte(`{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"example"},"versions":["1.0.0"]}]}`)
	var compressed bytes.Buffer
	f, e := flate.NewWriter(&compressed, flate.DefaultCompression)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.Write(body); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	for _, mode := range []string{"valid", "buffered trailing", "unread trailing", "truncated", "wrong CRC", "expanded overflow"} {
		t.Run(mode, func(t *testing.T) {
			payload := bytes.Clone(compressed.Bytes())
			crc := crc32.ChecksumIEEE(body)
			expanded := uint64(len(body))
			switch mode {
			case "buffered trailing":
				payload = append(payload, 0, 0, 0)
			case "unread trailing":
				payload = append(payload, make([]byte, 8192)...)
			case "truncated":
				payload = payload[:len(payload)-1]
			case "wrong CRC":
				crc ^= 1
			case "expanded overflow":
				expanded--
			}
			var b bytes.Buffer
			z := zip.NewWriter(&b)
			w, e := z.CreateRaw(&zip.FileHeader{Name: "TEST-1.json", Method: zip.Deflate, CRC32: crc, CompressedSize64: uint64(len(payload)), UncompressedSize64: expanded})
			if e != nil {
				t.Fatal(e)
			}
			if _, e = w.Write(payload); e != nil {
				t.Fatal(e)
			}
			if e = z.Close(); e != nil {
				t.Fatal(e)
			}
			if e = validateOSVDatabase(b.Bytes()); (e == nil) != (mode == "valid") {
				t.Fatalf("unexpected archive result: %v", e)
			}
		})
	}
}
