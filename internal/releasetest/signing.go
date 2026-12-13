// Package releasetest provides public, deterministic signing fixtures.
package releasetest

import (
	"crypto/ed25519"
	"crypto/sha256"
	"fmt"
)

func PrivateKey() ed25519.PrivateKey {
	seed := sha256.Sum256([]byte("acm offline release fixture key"))
	return ed25519.NewKeyFromSeed(seed[:])
}

func PublicKey() ed25519.PublicKey {
	return PrivateKey().Public().(ed25519.PublicKey)
}

func Manifest(version, checksum, asset string) []byte {
	return []byte(fmt.Sprintf("# acm-version v%s\n%s  %s\n", version, checksum, asset))
}

func Sign(manifest []byte) []byte {
	return ed25519.Sign(PrivateKey(), manifest)
}
