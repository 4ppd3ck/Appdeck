// Command release-sign manages off-GitHub Ed25519 release signing keys and
// signs SHA256SUMS files for AppDeck releases.
//
// Usage:
//
//	go run ./tools/release-sign keygen <key-file>
//	go run ./tools/release-sign pubkey <key-file | ->
//	go run ./tools/release-sign sign   <key-file | -> <file>
//
// When <key-file> is "-", the hex-encoded Ed25519 private key (or 32-byte seed)
// is read from the APPDECK_SIGNING_KEY environment variable.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "keygen":
		if len(os.Args) != 3 {
			usage()
		}
		cmdKeygen(os.Args[2])
	case "pubkey":
		if len(os.Args) != 3 {
			usage()
		}
		priv := loadPrivKey(os.Args[2])
		pub := priv.Public().(ed25519.PublicKey)
		fmt.Println(hex.EncodeToString(pub))
	case "sign":
		if len(os.Args) != 4 {
			usage()
		}
		priv := loadPrivKey(os.Args[2])
		data, err := os.ReadFile(os.Args[3])
		if err != nil {
			fatal(err.Error())
		}
		sig := ed25519.Sign(priv, data)
		sigPath := os.Args[3] + ".sig"
		if err := os.WriteFile(sigPath, []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0o644); err != nil {
			fatal(err.Error())
		}
		fmt.Printf("wrote %s\n", sigPath)
	default:
		usage()
	}
}

func cmdKeygen(path string) {
	if _, err := os.Stat(path); err == nil {
		fatal("refusing to overwrite existing key file: " + path)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		fatal(err.Error())
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		fatal(err.Error())
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(priv)+"\n"), 0o600); err != nil {
		fatal(err.Error())
	}
	fmt.Printf("private key written to %s (keep off GitHub)\n", path)
	fmt.Printf("public key: %s\n", hex.EncodeToString(pub))
}

func loadPrivKey(source string) ed25519.PrivateKey {
	var raw string
	if source == "-" {
		raw = os.Getenv("APPDECK_SIGNING_KEY")
		if raw == "" {
			fatal("APPDECK_SIGNING_KEY is empty")
		}
	} else {
		b, err := os.ReadFile(source)
		if err != nil {
			fatal(err.Error())
		}
		raw = string(b)
	}
	raw = strings.TrimSpace(raw)
	b, err := hex.DecodeString(raw)
	if err != nil {
		b, err = base64.StdEncoding.DecodeString(raw)
		if err != nil {
			fatal("invalid signing key encoding (expected hex or base64)")
		}
	}
	switch len(b) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(b)
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(b)
	default:
		fatal(fmt.Sprintf("invalid Ed25519 private key length %d (want %d or %d bytes)", len(b), ed25519.SeedSize, ed25519.PrivateKeySize))
		return nil
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: release-sign <keygen|pubkey|sign> ...")
	os.Exit(2)
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, "release-sign:", msg)
	os.Exit(1)
}
