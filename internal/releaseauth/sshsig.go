package releaseauth

import (
	"crypto/ed25519"
	"crypto/sha512"
	"encoding/base64"
	"encoding/binary"
	"encoding/pem"
)

const sshNamespace = "acm-release"

func SSHSignerLine(public ed25519.PublicKey) string {
	return sshNamespace + " ssh-ed25519 " + base64.StdEncoding.EncodeToString(sshPublicKey(public))
}

func sshStrings(values ...[]byte) []byte {
	var encoded []byte
	for _, value := range values {
		encoded = binary.BigEndian.AppendUint32(encoded, uint32(len(value)))
		encoded = append(encoded, value...)
	}
	return encoded
}

func SSHSignature(private ed25519.PrivateKey, message []byte) []byte {
	public := sshPublicKey(private.Public().(ed25519.PublicKey))
	digest := sha512.Sum512(message)
	metadata := sshStrings([]byte(sshNamespace), nil, []byte("sha512"))
	payload := append([]byte("SSHSIG"), metadata...)
	payload = append(payload, sshStrings(digest[:])...)
	signature := sshStrings([]byte("ssh-ed25519"), ed25519.Sign(private, payload))
	blob := binary.BigEndian.AppendUint32([]byte("SSHSIG"), 1)
	blob = append(blob, sshStrings(public)...)
	blob = append(blob, metadata...)
	blob = append(blob, sshStrings(signature)...)
	return pem.EncodeToMemory(&pem.Block{Type: "SSH SIGNATURE", Bytes: blob})
}

func sshPublicKey(public ed25519.PublicKey) []byte {
	return sshStrings([]byte("ssh-ed25519"), public)
}
