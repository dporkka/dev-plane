package factoryspec

import (
	"fmt"
	"regexp"
	"sort"
)

// StorageCompatibility describes claimed adapter capabilities, not verified
// provider behavior, source admission, tenant authority or credential access.
type StorageCompatibility struct {
	Version        int      `json:"version"`
	AdapterID      string   `json:"adapter_id"`
	RevisionSHA256 string   `json:"revision_sha256"`
	Operations     []string `json:"operations"`
	Guarantees     []string `json:"guarantees"`
}

// StorageCompatibilityResult is advisory. Compatibility is a comparison of
// declarations only; activation always requires separate qualified evidence.
type StorageCompatibilityResult struct {
	AdapterID            string   `json:"adapter_id"`
	RevisionSHA256       string   `json:"revision_sha256"`
	Version              int      `json:"version"`
	Mode                 string   `json:"mode"`
	Compatible           bool     `json:"compatible"`
	Missing              []string `json:"missing"`
	ActivationAuthorized bool     `json:"activation_authorized"`
}

var storageRevision = regexp.MustCompile("^[0-9a-f]{64}$")

func (c StorageCompatibility) Compare(required []string) (StorageCompatibilityResult, error) {
	var zero StorageCompatibilityResult
	if c.Version != 1 || !slug.MatchString(c.AdapterID) || !storageRevision.MatchString(c.RevisionSHA256) {
		return zero, fmt.Errorf("invalid storage compatibility identity")
	}
	ops := map[string]bool{"upload": true, "download": true, "head": true, "list": true, "delete": true, "signed-upload": true, "signed-download": true}
	guarantees := map[string]bool{"tenant-prefix-isolation": true, "bounded-pagination": true, "integrity-verification": true, "idempotent-delete": true, "signed-url-expiry": true}
	parse := func(values []string, allowed map[string]bool) (map[string]bool, error) {
		if len(values) == 0 || len(values) > len(allowed) {
			return nil, fmt.Errorf("invalid storage declaration size")
		}
		result := map[string]bool{}
		for _, v := range values {
			if !allowed[v] || result[v] {
				return nil, fmt.Errorf("invalid or duplicate storage declaration")
			}
			result[v] = true
		}
		return result, nil
	}
	have, err := parse(c.Operations, ops)
	if err != nil {
		return zero, err
	}
	claims, err := parse(c.Guarantees, guarantees)
	if err != nil {
		return zero, err
	}
	for _, v := range []string{"tenant-prefix-isolation", "bounded-pagination", "integrity-verification", "idempotent-delete"} {
		if !claims[v] {
			return zero, fmt.Errorf("missing mandatory storage guarantee")
		}
	}
	if (have["signed-upload"] || have["signed-download"]) && !claims["signed-url-expiry"] {
		return zero, fmt.Errorf("signed URL expiry guarantee required")
	}
	need, err := parse(required, ops)
	if err != nil {
		return zero, err
	}
	missing := []string{}
	for v := range need {
		if !have[v] {
			missing = append(missing, v)
		}
	}
	sort.Strings(missing)
	return StorageCompatibilityResult{AdapterID: c.AdapterID, RevisionSHA256: c.RevisionSHA256, Version: 1, Mode: "advisory", Compatible: len(missing) == 0, Missing: missing, ActivationAuthorized: false}, nil
}
