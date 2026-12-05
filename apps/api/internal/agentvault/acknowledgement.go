package agentvault

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
)

const maxAcknowledgementBytes = 8192

// keyedCapturePath matches the public AgentVault keyed capture contract.
func keyedCapturePath(externalID string) string {
	return fmt.Sprintf("00-inbox/ext_%x.md", sha256.Sum256([]byte(externalID)))
}

// validateAcknowledgement requires a bounded, unambiguous acknowledgement
// of this event's canonical path. It does not establish content integrity
// against a malicious receiver; the endpoint remains a trusted boundary.
func validateAcknowledgement(resp *http.Response, externalID, expectedDigest string) error {
	invalid := errors.New("agentvault invalid capture acknowledgement")
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || resp.StatusCode != http.StatusOK || externalID == "" {
		return invalid
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAcknowledgementBytes+1))
	if err != nil || len(body) > maxAcknowledgementBytes {
		return invalid
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') {
		return invalid
	}
	seen := map[string]bool{}
	var path, digest string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return invalid
		}
		key, ok := k.(string)
		if !ok || seen[key] {
			return invalid
		}
		seen[key] = true
		value, err := dec.Token()
		if err != nil {
			return invalid
		}
		switch key {
		case "path":
			path, ok = value.(string)
			if !ok {
				return invalid
			}
		case "payload_sha256":
			digest, ok = value.(string)
			if !ok || expectedDigest == "" {
				return invalid
			}
		case "idempotent":
			if _, ok = value.(bool); !ok {
				return invalid
			}
		default:
			return invalid
		}
	}
	token, err = dec.Token()
	if err != nil || token != json.Delim('}') || path != keyedCapturePath(externalID) || digest != expectedDigest {
		return invalid
	}
	if _, err = dec.Token(); !errors.Is(err, io.EOF) {
		return invalid
	}
	return nil
}
