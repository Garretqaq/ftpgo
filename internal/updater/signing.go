package updater

import (
	"crypto/ed25519"
	"crypto/sha256"
)

// privateKeyOf normalises a base64-decoded seed or private key.
func privateKeyOf(raw []byte) (ed25519.PrivateKey, error) {
	switch len(raw) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(raw), nil
	default:
		return nil, newErrorf(CodeInternal, "signing key must be a 32-byte seed or a 64-byte Ed25519 key")
	}
}

// SignCanonical signs already canonicalised bytes. It exists for the publishing
// tool; the desktop app never signs anything. A malformed key fails loudly
// instead of producing a signature no client can verify.
func SignCanonical(privateKey []byte, canonical []byte) ([]byte, error) {
	key, err := privateKeyOf(privateKey)
	if err != nil {
		return nil, err
	}
	return ed25519.Sign(key, canonical), nil
}

// PublicKeyOf returns the base64 public half for a private key, used when
// configuring the compiled-in trust root.
func PublicKeyOf(privateKey []byte) (string, error) {
	key, err := privateKeyOf(privateKey)
	if err != nil {
		return "", err
	}
	return encodeBase64(key.Public().(ed25519.PublicKey)), nil
}

// SHA256Hex is the digest format the manifest uses for asset checksums.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	const hexDigits = "0123456789abcdef"
	out := make([]byte, 0, 64)
	for _, b := range sum {
		out = append(out, hexDigits[b>>4], hexDigits[b&0xf])
	}
	return string(out)
}
