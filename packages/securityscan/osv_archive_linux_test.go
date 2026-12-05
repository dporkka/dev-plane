//go:build linux

package securityscan

import (
	"archive/zip"
	"bytes"
	"context"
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
		{"reversed range", "TEST-1.json", `{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"example"},"ranges":[{"type":"SEMVER","events":[{"introduced":"2.0.0"},{"fixed":"1.0.0"}]}]}]}`, false},
		{"invalid prerelease", "TEST-1.json", `{"id":"TEST-1","affected":[{"package":{"ecosystem":"npm","name":"example"},"versions":["1.0.0-01"]}]}`, false},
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
