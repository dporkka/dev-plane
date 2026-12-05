package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
)

const sourceRevocationPath = "/etc/dev-plane/source-revocations.json"
const maxRevocationBytes = 96 * 1024
const maxRevokedGrants = 1024

type sourceRevocationState struct {
	Version         int      `json:"version"`
	AuthoritySHA256 string   `json:"authority_sha256"`
	RevokedGrants   []string `json:"revoked_grants"`
}

// Only a root-controlled caller may supply this state. Canonical grant
// identity is stable across envelope whitespace, unlike raw receipt custody.
func verifySourceRevocation(raw []byte, key ed25519.PublicKey, auth sourceAuthorization) error {
	if len(raw) == 0 || len(raw) > maxRevocationBytes || len(key) != ed25519.PublicKeySize || digest(key) != auth.AuthoritySHA256 || !sourceSHA256.MatchString(auth.GrantID) {
		return fmt.Errorf("source authority changed or unavailable")
	}
	var state sourceRevocationState
	if err := json.Unmarshal(raw, &state); err != nil {
		return fmt.Errorf("invalid source revocation manifest")
	}
	canonical, err := json.Marshal(state)
	var compact bytes.Buffer
	if err != nil || json.Compact(&compact, raw) != nil || !bytes.Equal(compact.Bytes(), canonical) || state.Version != 1 || state.AuthoritySHA256 != auth.AuthoritySHA256 || state.RevokedGrants == nil || len(state.RevokedGrants) > maxRevokedGrants {
		return fmt.Errorf("invalid source revocation manifest")
	}
	previous := ""
	for _, id := range state.RevokedGrants {
		if !sourceSHA256.MatchString(id) || id <= previous {
			return fmt.Errorf("invalid source revocation inventory")
		}
		previous = id
		if id == auth.GrantID {
			return fmt.Errorf("source grant revoked")
		}
	}
	return nil
}
