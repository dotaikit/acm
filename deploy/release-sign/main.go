package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"acm/internal/releaseauth"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(arguments []string) error {
	if len(arguments) == 0 {
		return errors.New("usage: release-sign keygen|sign|verify")
	}
	flags := flag.NewFlagSet("release-sign", flag.ContinueOnError)
	private := flags.String("private", "", "private key file (keygen only)")
	public := flags.String("public", "internal/releaseauth/release.pub", "public key file")
	sums := flags.String("sums", "dist/checksums.txt", "checksum manifest")
	tag := flags.String("tag", "", "release version")
	printSigner := flags.Bool("print-signer", false, "print the verified OpenSSH allowed signer line")
	if err := flags.Parse(arguments[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected signing arguments")
	}
	switch arguments[0] {
	case "keygen":
		return keygen(*private, *public)
	case "sign":
		return sign(*public, *sums)
	case "verify":
		return verify(*sums, *tag, *printSigner)
	default:
		return errors.New("unknown signing command")
	}
}

func keygen(privatePath, publicPath string) error {
	if privatePath == "" || privatePath == publicPath {
		return errors.New("provide distinct private and public key paths")
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return errors.New("cannot generate release key")
	}
	if err := writeNewFile(privatePath, hex.EncodeToString(private)+"\n", 0600); err != nil {
		return fmt.Errorf("cannot write new private key: %w", err)
	}
	if err := writeNewFile(publicPath, hex.EncodeToString(public)+"\n", 0644); err != nil {
		return errors.New("cannot write public key; private key remains at the specified path")
	}
	fmt.Println(releaseauth.SSHSignerLine(public))
	return nil
}

func writeNewFile(path, content string, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, writeErr := file.WriteString(content)
	return errors.Join(writeErr, file.Close())
}

func verify(path, tag string, printSigner bool) error {
	if tag == "" {
		return errors.New("release tag is required")
	}
	key, err := releaseauth.PublicKey()
	if err != nil {
		return err
	}
	manifest, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	signature, err := os.ReadFile(path + ".sig")
	if err != nil {
		return err
	}
	if err := releaseauth.Verify(key, manifest, signature, tag); err != nil {
		return err
	}
	if printSigner {
		fmt.Println(releaseauth.SSHSignerLine(key))
	}
	return nil
}

func sign(publicPath, sumsPath string) error {
	private, err := hex.DecodeString(strings.TrimSpace(os.Getenv("ACM_SIGNING_KEY")))
	if err != nil || len(private) != ed25519.PrivateKeySize {
		return errors.New("ACM_SIGNING_KEY must contain the hex ed25519 private key")
	}
	derived := ed25519.NewKeyFromSeed(private[:ed25519.SeedSize])
	if !ed25519.PrivateKey(private).Equal(derived) {
		return errors.New("invalid release private key")
	}
	public, err := os.ReadFile(publicPath)
	if err != nil || strings.TrimSpace(string(public)) != hex.EncodeToString(derived.Public().(ed25519.PublicKey)) {
		return errors.New("signing key does not match the embedded public key")
	}
	sums, err := os.ReadFile(sumsPath)
	if err != nil {
		return errors.New("cannot read checksum manifest")
	}
	signature := ed25519.Sign(private, sums)
	if os.WriteFile(sumsPath+".sig", signature, 0644) != nil {
		return errors.New("cannot write checksum signature")
	}
	if os.WriteFile(sumsPath+".sshsig", releaseauth.SSHSignature(derived, sums), 0644) != nil {
		return errors.New("cannot write SSH checksum signature")
	}
	return nil
}
