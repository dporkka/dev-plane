//go:build linux

package securityscan

import (
	"archive/zip"
	"bytes"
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
