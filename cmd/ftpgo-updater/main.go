// Command ftpgo-updater applies a prepared update transaction.
//
// It is spawned by the running app with a fixed protocol:
//
//	ftpgo-updater install --transaction <id>
//	ftpgo-updater version
//	ftpgo-updater verify --manifest <file> --sig <file>
//
// Every path it touches is derived from the private update directory; the
// command line can only name a transaction id (design Q86).
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"ftpgo/internal/store"
	"ftpgo/internal/updater"
	"ftpgo/internal/version"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("ftpgo-updater: ")
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "install":
		os.Exit(runInstall(os.Args[2:]))
	case "version":
		fmt.Printf("ftpgo-updater %s (%s)\n", version.Display(), version.Mode())
	case "verify":
		os.Exit(runVerify(os.Args[2:]))
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, "usage:\n  ftpgo-updater install --transaction <id>\n  ftpgo-updater version\n  ftpgo-updater verify --manifest <file> --sig <file>\n")
}

func runInstall(args []string) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	txID := fs.String("transaction", "", "transaction id")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "unexpected positional arguments")
		return 2
	}
	if err := updater.ValidateTxID(*txID); err != nil {
		log.Printf("invalid transaction: %v", err)
		return 2
	}
	root, err := updateRoot()
	if err != nil {
		log.Printf("cannot resolve the update directory: %v", err)
		return 1
	}
	keys, err := trustedKeys()
	if err != nil {
		log.Printf("no update signing key: %v", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	deps := updater.NewRunnerDeps(root, keys)
	deps.Log = func(message string) { log.Print(message) }
	if err := deps.Run(ctx, *txID); err != nil {
		log.Printf("update failed: %v", err)
		return 1
	}
	return 0
}

func runVerify(args []string) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	manifestPath := fs.String("manifest", "", "manifest file")
	sigPath := fs.String("sig", "", "detached signature file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *manifestPath == "" || *sigPath == "" {
		fmt.Fprintln(os.Stderr, "verify needs --manifest and --sig")
		return 2
	}
	keys, err := trustedKeys()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	raw, err := os.ReadFile(*manifestPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	sig, err := os.ReadFile(*sigPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if err := updater.VerifySignature(keys, raw, string(sig)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	m, err := updater.ParseManifest(raw)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("manifest %s verified\n", m.Version)
	return 0
}

// updateRoot resolves the private update directory. Validation builds may
// redirect it for tests; release builds always use the real data directory.
func updateRoot() (string, error) {
	if version.Mode() != version.ModeRelease {
		if override := os.Getenv("FTPGO_UPDATE_ROOT"); override != "" {
			return override, nil
		}
	}
	dataDir, err := store.DefaultDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dataDir, "updates"), nil
}

// trustedKeys returns the signing keys this build trusts. Release builds use the
// compiled-in production root only; the updater never reads trust material from
// the environment or from the transaction it processes.
func trustedKeys() (updater.KeyRing, error) {
	if version.Mode() == version.ModeRelease {
		ring, err := updater.ProductionKeyRing()
		if err != nil {
			return nil, err
		}
		return ring, nil
	}
	if ring := updater.DevKeyRingFromEnv(); len(ring) > 0 {
		return ring, nil
	}
	return updater.ProductionKeyRing()
}
