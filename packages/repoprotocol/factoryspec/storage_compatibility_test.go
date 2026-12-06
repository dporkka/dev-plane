package factoryspec

import (
	"strings"
	"testing"
)

func validStorageContract() StorageCompatibility {
	return StorageCompatibility{Version: 1, AdapterID: "object-storage", RevisionSHA256: strings.Repeat("a", 64),
		Operations: []string{"upload", "download", "head", "list", "delete"},
		Guarantees: []string{"tenant-prefix-isolation", "bounded-pagination", "integrity-verification", "idempotent-delete"}}
}

func TestStorageCompatibilityAdvisoryOnly(t *testing.T) {
	c := validStorageContract()
	result, err := c.Compare([]string{"download", "upload"})
	if err != nil || !result.Compatible || result.ActivationAuthorized || result.Mode != "advisory" {
		t.Fatalf("unexpected result %+v %v", result, err)
	}
	if c.Operations[0] != "upload" {
		t.Fatal("mutated caller input")
	}
}

func TestStorageCompatibilityMissingOperation(t *testing.T) {
	result, err := validStorageContract().Compare([]string{"signed-upload"})
	if err != nil || result.Compatible || len(result.Missing) != 1 || result.Missing[0] != "signed-upload" || result.ActivationAuthorized {
		t.Fatalf("%+v %v", result, err)
	}
}

func TestStorageCompatibilityRejectsInvalid(t *testing.T) {
	cases := []struct {
		name   string
		change func(*StorageCompatibility)
	}{
		{"version", func(c *StorageCompatibility) { c.Version = 2 }},
		{"revision", func(c *StorageCompatibility) { c.RevisionSHA256 = "latest" }},
		{"identity", func(c *StorageCompatibility) { c.AdapterID = "https://example.com" }},
		{"duplicate", func(c *StorageCompatibility) { c.Operations = append(c.Operations, "upload") }},
		{"unknown", func(c *StorageCompatibility) { c.Operations = append(c.Operations, "execute") }},
		{"missing-guarantee", func(c *StorageCompatibility) { c.Guarantees = c.Guarantees[1:] }},
		{"unknown-guarantee", func(c *StorageCompatibility) { c.Guarantees = append(c.Guarantees, "trust-me") }},
		{"unsigned-expiry", func(c *StorageCompatibility) { c.Operations = append(c.Operations, "signed-upload") }},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			c := validStorageContract()
			tt.change(&c)
			r, e := c.Compare([]string{"upload"})
			if e == nil || r.ActivationAuthorized || r.Compatible {
				t.Fatalf("accepted %+v %v", r, e)
			}
		})
	}
}

func TestStorageCompatibilityRejectsBadRequirements(t *testing.T) {
	for _, r := range [][]string{nil, {"upload", "upload"}, {"execute"}} {
		if _, e := validStorageContract().Compare(r); e == nil {
			t.Fatalf("accepted %v", r)
		}
	}
}
func TestStorageCompatibilitySignedExpiry(t *testing.T) {
	c := validStorageContract()
	c.Operations = append(c.Operations, "signed-upload")
	c.Guarantees = append(c.Guarantees, "signed-url-expiry")
	r, e := c.Compare([]string{"signed-upload"})
	if e != nil || !r.Compatible || r.ActivationAuthorized {
		t.Fatalf("%+v %v", r, e)
	}
}

func TestStorageCompatibilityResultBindsDeclaration(t *testing.T) {
	c := validStorageContract()
	r, e := c.Compare([]string{"signed-upload", "signed-download"})
	if e != nil || r.AdapterID != c.AdapterID || r.RevisionSHA256 != c.RevisionSHA256 || strings.Join(r.Missing, ",") != "signed-download,signed-upload" {
		t.Fatalf("%+v %v", r, e)
	}
}
