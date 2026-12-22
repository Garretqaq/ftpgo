package updater

import (
	"crypto/ed25519"
	"encoding/base64"
	"strings"
)

// KeyIDProduction is the identifier expected in production manifests. A
// manifest that names an unknown key id is rejected outright (design Q112).
const KeyIDProduction = "release-1"

// productionPublicKeys is the compiled-in trust root for release builds. The
// private half lives only in the protected CI environment / external key store.
//
// Maintainers paste the base64 (std encoding) Ed25519 public key once per key
// rotation. An empty entry means "no trust root configured": release builds then
// fail closed and never install anything.
var productionPublicKeys = map[string]string{
	// release-1 signs v0.3.0 and later. Rotate by adding a new id and keeping the
	// old key until every version that trusts it has been retired (design Q112).
	KeyIDProduction: "/4NzM699CZDb19gaas2Ah/N1Nk3KlPcXqMQIjeu1AHQ=",
}

// KeyRing maps manifest key ids to trusted Ed25519 public keys. It is built from
// compiled-in material only; no configuration file, environment variable or
// remote document can add a key to a release build.
type KeyRing map[string]ed25519.PublicKey

// NewKeyRing decodes base64 Ed25519 public keys, skipping empty entries.
func NewKeyRing(encoded map[string]string) (KeyRing, error) {
	ring := KeyRing{}
	for id, raw := range encoded {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
		if err != nil {
			return nil, newErrorf(CodeTrustRootMissing, "public key %q is not valid base64", id).WithCause(err)
		}
		if len(key) != ed25519.PublicKeySize {
			return nil, newErrorf(CodeTrustRootMissing, "public key %q has the wrong size", id)
		}
		ring[id] = ed25519.PublicKey(key)
	}
	return ring, nil
}

// ProductionKeyRing returns the compiled-in production trust root.
func ProductionKeyRing() (KeyRing, error) { return NewKeyRing(productionPublicKeys) }

// Verify checks a detached signature: the message is the canonical JSON of the
// manifest, signed with Ed25519 by the key named by keyID.
func (r KeyRing) Verify(keyID string, message, sig []byte) error {
	if keyID == "" {
		return newErrorf(CodeManifestInvalid, "manifest is missing key_id")
	}
	key, ok := r[keyID]
	if !ok {
		return newErrorf(CodeManifestSignatureInvalid, "unknown signing key %q", keyID)
	}
	if len(sig) != ed25519.SignatureSize {
		return newErrorf(CodeManifestSignatureInvalid, "signature has the wrong size")
	}
	if !ed25519.Verify(key, message, sig) {
		return newErrorf(CodeManifestSignatureInvalid, "signature does not match manifest")
	}
	return nil
}

// DecodeSignature decodes a detached base64 signature, rejecting anything that
// is not exactly one Ed25519 signature.
func DecodeSignature(raw []byte) ([]byte, error) {
	if len(raw) > MaxManifestSigBytes {
		return nil, newErrorf(CodeResourceLimit, "signature file is too large")
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, newErrorf(CodeManifestSignatureInvalid, "signature file is empty")
	}
	sig, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, newErrorf(CodeManifestSignatureInvalid, "signature is not valid base64").WithCause(err)
	}
	if len(sig) != ed25519.SignatureSize {
		return nil, newErrorf(CodeManifestSignatureInvalid, "signature has the wrong size")
	}
	return sig, nil
}

// EncodeSignature renders a detached signature for the release tooling and tests.
func EncodeSignature(sig []byte) string { return encodeBase64(sig) }

func encodeBase64(raw []byte) string { return base64.StdEncoding.EncodeToString(raw) }
