// Command ftpgo-manifest signs, verifies and canonicalises update manifests.
//
// It is a publishing tool: it is built only in the release workflow and is never
// shipped inside the desktop app. Signing runs here (not in the Python release
// script) so the bytes that get signed are produced by exactly the same
// canonicalisation code the client verifies with.
package main

import (
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"strings"

	"ftpgo/internal/updater"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "canonicalize":
		os.Exit(runCanonicalize(os.Args[2:]))
	case "sign":
		os.Exit(runSign(os.Args[2:]))
	case "verify":
		os.Exit(runVerify(os.Args[2:]))
	case "pubkey":
		os.Exit(runPubKey(os.Args[2:]))
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `usage:
  ftpgo-manifest canonicalize --manifest <file>
  ftpgo-manifest sign --manifest <file> --key-file <file> --out <file> [--key-id <id>]
  ftpgo-manifest verify --manifest <file> --sig <file> --public-key <base64> [--key-id <id>]
  ftpgo-manifest pubkey --key-file <file>
`)
}

func runCanonicalize(args []string) int {
	fs := flag.NewFlagSet("canonicalize", flag.ContinueOnError)
	manifestPath := fs.String("manifest", "", "manifest file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	raw, err := os.ReadFile(*manifestPath)
	if err != nil {
		fail(err)
		return 1
	}
	canonical, err := updater.CanonicalizeRawJSON(raw)
	if err != nil {
		fail(err)
		return 1
	}
	os.Stdout.Write(canonical)
	fmt.Println()
	return 0
}

func runSign(args []string) int {
	fs := flag.NewFlagSet("sign", flag.ContinueOnError)
	manifestPath := fs.String("manifest", "", "manifest file")
	keyPath := fs.String("key-file", "", "base64 Ed25519 private key")
	outPath := fs.String("out", "", "signature output file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *manifestPath == "" || *keyPath == "" || *outPath == "" {
		fmt.Fprintln(os.Stderr, "sign needs --manifest, --key-file and --out")
		return 2
	}
	priv, err := readPrivateKey(*keyPath)
	if err != nil {
		fail(err)
		return 1
	}
	raw, err := os.ReadFile(*manifestPath)
	if err != nil {
		fail(err)
		return 1
	}
	canonical, err := updater.CanonicalizeRawJSON(raw)
	if err != nil {
		fail(err)
		return 1
	}
	sig, err := updater.SignCanonical(priv, canonical)
	if err != nil {
		fail(err)
		return 1
	}
	if err := os.WriteFile(*outPath, []byte(updater.EncodeSignature(sig)+"\n"), 0o600); err != nil {
		fail(err)
		return 1
	}
	fmt.Printf("signed %s -> %s\n", *manifestPath, *outPath)
	return 0
}

func runVerify(args []string) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	manifestPath := fs.String("manifest", "", "manifest file")
	sigPath := fs.String("sig", "", "signature file")
	publicKey := fs.String("public-key", "", "base64 Ed25519 public key")
	keyID := fs.String("key-id", updater.KeyIDProduction, "signing key id")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *manifestPath == "" || *sigPath == "" || *publicKey == "" {
		fmt.Fprintln(os.Stderr, "verify needs --manifest, --sig and --public-key")
		return 2
	}
	ring, err := updater.NewKeyRing(map[string]string{*keyID: *publicKey})
	if err != nil {
		fail(err)
		return 1
	}
	raw, err := os.ReadFile(*manifestPath)
	if err != nil {
		fail(err)
		return 1
	}
	sig, err := os.ReadFile(*sigPath)
	if err != nil {
		fail(err)
		return 1
	}
	if err := updater.VerifySignature(ring, raw, string(sig)); err != nil {
		fail(err)
		return 1
	}
	manifest, err := updater.ParseManifest(raw)
	if err != nil {
		fail(err)
		return 1
	}
	fmt.Printf("ok: manifest %s with %d assets\n", manifest.Version, len(manifest.Assets))
	return 0
}

func runPubKey(args []string) int {
	fs := flag.NewFlagSet("pubkey", flag.ContinueOnError)
	keyPath := fs.String("key-file", "", "base64 Ed25519 private key")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *keyPath == "" {
		fmt.Fprintln(os.Stderr, "pubkey needs --key-file")
		return 2
	}
	priv, err := readPrivateKey(*keyPath)
	if err != nil {
		fail(err)
		return 1
	}
	pub, err := updater.PublicKeyOf(priv)
	if err != nil {
		fail(err)
		return 1
	}
	fmt.Println(pub)
	return 0
}

func readPrivateKey(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("private key is not valid base64: %w", err)
	}
	return key, nil
}

func fail(err error) { fmt.Fprintln(os.Stderr, "error:", err) }
