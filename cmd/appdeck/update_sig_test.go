package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVerifyReleaseSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("signed-appdeck-release-archive")
	sum := sha256.Sum256(payload)
	sumsContent := fmt.Sprintf("%s  AppDeck-darwin-arm64.zip\n", hex.EncodeToString(sum[:]))
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(sumsContent)))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/SHA256SUMS":
			w.Write([]byte(sumsContent))
		case "/SHA256SUMS.sig":
			w.Write([]byte(sig + "\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	asset := releaseAsset{Name: "AppDeck-darwin-arm64.zip", URL: srv.URL + "/AppDeck-darwin-arm64.zip"}
	rel := &ghReleaseInfo{
		Tag: "v1.0.0",
		Assets: []releaseAsset{
			asset,
			{Name: "SHA256SUMS", URL: srv.URL + "/SHA256SUMS"},
			{Name: "SHA256SUMS.sig", URL: srv.URL + "/SHA256SUMS.sig"},
		},
	}

	// Valid signature + matching payload passes.
	if err := verifyReleaseSignature(rel, asset, payload, pub, nil); err != nil {
		t.Fatalf("valid signed release rejected: %v", err)
	}

	// Tampered payload fails.
	if err := verifyReleaseSignature(rel, asset, []byte("tampered"), pub, nil); err == nil {
		t.Fatal("tampered payload was accepted")
	}

	// Wrong public key fails.
	otherPub, _, _ := ed25519.GenerateKey(rand.Reader)
	if err := verifyReleaseSignature(rel, asset, payload, otherPub, nil); err == nil {
		t.Fatal("signature verified under wrong public key")
	}

	// Missing SHA256SUMS.sig fails.
	unsignedRel := &ghReleaseInfo{
		Tag:    "v1.0.0",
		Assets: []releaseAsset{asset, {Name: "SHA256SUMS", URL: srv.URL + "/SHA256SUMS"}},
	}
	if err := verifyReleaseSignature(unsignedRel, asset, payload, pub, nil); err == nil || !strings.Contains(err.Error(), "SHA256SUMS.sig") {
		t.Fatalf("unsigned release error = %v, want SHA256SUMS.sig refusal", err)
	}
}

func TestReleasePubKeyEnv(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("LAUNCHER_RELEASE_PUBKEY", hex.EncodeToString(pub))
	got, err := releasePubKey()
	if err != nil || !got.Equal(pub) {
		t.Fatalf("releasePubKey() = %v, %v; want %x", got, err, pub)
	}
	t.Setenv("LAUNCHER_RELEASE_PUBKEY", "not-a-key")
	if _, err := releasePubKey(); err == nil {
		t.Fatal("invalid LAUNCHER_RELEASE_PUBKEY accepted")
	}
}
