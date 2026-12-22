package updater

import (
	"os"
	"strings"
)

// devKeyRing reads the trust root a development build uses to verify a locally
// signed test manifest. Release builds ignore the environment entirely: the
// production trust root is compiled in (design Q100).
func devKeyRing() (KeyRing, error) {
	pub := strings.TrimSpace(os.Getenv("FTPGO_UPDATE_DEV_PUBKEY"))
	if pub == "" {
		return KeyRing{}, nil
	}
	id := strings.TrimSpace(os.Getenv("FTPGO_UPDATE_DEV_KEY_ID"))
	if id == "" {
		id = "dev-local"
	}
	return NewKeyRing(map[string]string{id: pub})
}

// DevKeyRingFromEnv exposes the development trust root for test tooling and for
// the updater binary of non-release builds.
func DevKeyRingFromEnv() KeyRing {
	ring, err := devKeyRing()
	if err != nil {
		return KeyRing{}
	}
	return ring
}
