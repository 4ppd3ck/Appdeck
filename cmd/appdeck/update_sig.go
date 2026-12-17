package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
)

// releaseSigningPubKey is the hex- or base64-encoded Ed25519 public key
// stamped into release builds by release.sh (-X main.releaseSigningPubKey=...).
// Keeping the matching private key off GitHub ensures a compromised GitHub
// account cannot forge a valid SHA256SUMS.sig for a release update.
var releaseSigningPubKey = ""

// releasePubKey returns the configured Ed25519 public key, or nil when none
// is configured (dev builds without a stamped key or LAUNCHER_RELEASE_PUBKEY).
func releasePubKey() (ed25519.PublicKey, error) {
	raw := strings.TrimSpace(os.Getenv("LAUNCHER_RELEASE_PUBKEY"))
	if raw == "" {
		raw = strings.TrimSpace(releaseSigningPubKey)
	}
	if raw == "" {
		return nil, nil
	}
	b, err := hex.DecodeString(raw)
	if err != nil {
		b, err = base64.StdEncoding.DecodeString(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid release signing public key")
		}
	}
	if len(b) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid release signing public key length %d (want %d)", len(b), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(b), nil
}

func findReleaseAsset(rel *ghReleaseInfo, name string) (releaseAsset, bool) {
	if rel == nil {
		return releaseAsset{}, false
	}
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, name) {
			return a, true
		}
	}
	return releaseAsset{}, false
}

func decodeReleaseSig(data []byte) ([]byte, error) {
	if len(data) == ed25519.SignatureSize {
		return data, nil
	}
	s := strings.TrimSpace(string(data))
	if b, err := base64.StdEncoding.DecodeString(s); err == nil && len(b) == ed25519.SignatureSize {
		return b, nil
	}
	if b, err := hex.DecodeString(s); err == nil && len(b) == ed25519.SignatureSize {
		return b, nil
	}
	return nil, fmt.Errorf("invalid SHA256SUMS.sig format (expected %d-byte Ed25519 signature)", ed25519.SignatureSize)
}

// verifyReleaseSignature verifies the release's SHA256SUMS.sig against
// pubKey over the exact SHA256SUMS bytes, and then verifies that the
// downloaded asset bytes match their entry in SHA256SUMS.
func verifyReleaseSignature(rel *ghReleaseInfo, asset releaseAsset, body []byte, pubKey ed25519.PublicKey, job *jobLog) error {
	sumsAsset, ok := findReleaseAsset(rel, "SHA256SUMS")
	if !ok {
		return fmt.Errorf("release %s is missing SHA256SUMS — refusing unverified update", rel.Tag)
	}
	sigAsset, ok := findReleaseAsset(rel, "SHA256SUMS.sig")
	if !ok {
		return fmt.Errorf("release %s is missing SHA256SUMS.sig — refusing unsigned update", rel.Tag)
	}
	sumsData, _, err := fetchForImportCtx(job.Context(), sumsAsset.URL, job)
	if err != nil {
		return fmt.Errorf("fetching %s: %v", sumsAsset.Name, err)
	}
	sigRaw, _, err := fetchForImportCtx(job.Context(), sigAsset.URL, job)
	if err != nil {
		return fmt.Errorf("fetching %s: %v", sigAsset.Name, err)
	}
	sig, err := decodeReleaseSig(sigRaw)
	if err != nil {
		return err
	}
	if !ed25519.Verify(pubKey, sumsData, sig) {
		return fmt.Errorf("release signature verification failed for %s — SHA256SUMS.sig does not match the trusted signing key", rel.Tag)
	}
	want := ""
	for _, line := range strings.Split(string(sumsData), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == asset.Name {
			want = fields[0]
			break
		}
	}
	if len(want) != 64 {
		return fmt.Errorf("signed SHA256SUMS has no sha256 entry for %s", asset.Name)
	}
	sum := sha256.Sum256(body)
	if !strings.EqualFold(want, hex.EncodeToString(sum[:])) {
		return fmt.Errorf("sha256 mismatch against signed SHA256SUMS for %s", asset.Name)
	}
	return nil
}
