//go:build !linux

package main

import (
	"crypto/ed25519"
	"fmt"
)

func loadSourceAuthority() (ed25519.PublicKey, error) {
	return nil, fmt.Errorf("trusted source authority requires Linux")
}

func checkSourceRevocation(sourceAuthorization) error {
	return fmt.Errorf("trusted source authority requires Linux")
}
