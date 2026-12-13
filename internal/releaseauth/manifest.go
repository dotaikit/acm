package releaseauth

import (
	"crypto/ed25519"
	_ "embed"
	"encoding/hex"
	"errors"
	"strings"
)

//go:embed release.pub
var publicKey string

func PublicKey() (ed25519.PublicKey, error) {
	key, err := hex.DecodeString(strings.TrimSpace(publicKey))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("release verification key is not configured")
	}
	return ed25519.PublicKey(key), nil
}

func Verify(key ed25519.PublicKey, manifest, signature []byte, tag string) error {
	if len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, manifest, signature) {
		return errors.New("invalid release manifest signature")
	}
	const prefix = "# acm-version "
	count := 0
	for _, line := range strings.Split(string(manifest), "\n") {
		if strings.HasPrefix(line, prefix) {
			count++
			if line != prefix+tag {
				return errors.New("signed release version mismatch")
			}
		}
	}
	if count != 1 {
		return errors.New("expected exactly one signed release version")
	}
	return nil
}
