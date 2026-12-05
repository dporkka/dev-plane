package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

const sourceGrantDomain = "dev-plane/private-source-grant/v1\x00"
const maxSourceGrantLifetime = 15 * time.Minute
const sourceAuthorityPath = "/etc/dev-plane/source-authority.pub"

type sourceGrant struct {
	Version      int       `json:"version"`
	Purpose      string    `json:"purpose"`
	PolicySHA256 string    `json:"policy_sha256"`
	IssuedAt     time.Time `json:"issued_at"`
	ExpiresAt    time.Time `json:"expires_at"`
}
type signedSourceGrant struct {
	Grant     sourceGrant `json:"grant"`
	Signature string      `json:"signature"`
}
type sourceAuthorization struct {
	GrantID         string    `json:"grant_id"`
	GrantSHA256     string    `json:"grant_sha256"`
	AuthoritySHA256 string    `json:"authority_sha256"`
	ExpiresAt       time.Time `json:"expires_at"`
}

func verifySourceGrant(raw []byte, key ed25519.PublicKey, pin string, now time.Time) (sourceAuthorization, error) {
	var result sourceAuthorization
	if len(raw) == 0 || len(raw) > 8192 || len(key) != ed25519.PublicKeySize || !sourceSHA256.MatchString(pin) {
		return result, fmt.Errorf("invalid signed source grant bounds")
	}
	var signed signedSourceGrant
	if err := json.Unmarshal(raw, &signed); err != nil {
		return result, fmt.Errorf("invalid signed source grant")
	}
	canonical, err := json.Marshal(signed)
	var compact bytes.Buffer
	if err != nil || json.Compact(&compact, raw) != nil || !bytes.Equal(compact.Bytes(), canonical) {
		return result, fmt.Errorf("noncanonical signed source grant")
	}
	g := signed.Grant
	if g.Version != 1 || g.Purpose != "private-source-read" || g.PolicySHA256 != pin || g.IssuedAt.IsZero() || g.IssuedAt.After(now) || !now.Before(g.ExpiresAt) || !g.ExpiresAt.After(g.IssuedAt) || g.ExpiresAt.Sub(g.IssuedAt) > maxSourceGrantLifetime {
		return result, fmt.Errorf("source grant outside authorized scope or lifetime")
	}
	sig, err := hex.DecodeString(signed.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize || hex.EncodeToString(sig) != signed.Signature {
		return result, fmt.Errorf("invalid source grant signature encoding")
	}
	message, err := json.Marshal(g)
	if err != nil || !ed25519.Verify(key, append([]byte(sourceGrantDomain), message...), sig) {
		return result, fmt.Errorf("source grant signature verification failed")
	}
	return sourceAuthorization{GrantID: digest(canonical), GrantSHA256: digest(raw), AuthoritySHA256: digest(key), ExpiresAt: g.ExpiresAt}, nil
}
func sourceGrantFile(filename string, key ed25519.PublicKey, pin string) (sourceAuthorization, error) {
	var zero sourceAuthorization
	f, err := openReceipt(filename)
	if err != nil {
		return zero, err
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil {
		return zero, err
	}
	return verifySourceGrant(raw, key, pin, time.Now())
}
