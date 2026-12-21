package updater

import (
	"encoding/json"
	"os"
	"testing"
)

// TestCanonicalJSONVectors checks the Go implementation against the shared test
// vectors that scripts/update_manifest.py also verifies. Both sides implement the
// canonicalisation independently, so matching vectors prove the two
// implementations have not drifted (design Q105).
func TestCanonicalJSONVectors(t *testing.T) {
	raw, err := os.ReadFile("testdata/jcs_vectors.json")
	if err != nil {
		t.Fatalf("read vectors: %v", err)
	}
	var vectors []struct {
		Name      string          `json:"name"`
		Input     json.RawMessage `json:"input"`
		Canonical string          `json:"canonical"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatalf("parse vectors: %v", err)
	}
	if len(vectors) == 0 {
		t.Fatal("no vectors found")
	}
	for _, vector := range vectors {
		t.Run(vector.Name, func(t *testing.T) {
			got, err := CanonicalizeRawJSON(vector.Input)
			if err != nil {
				t.Fatalf("canonicalize: %v", err)
			}
			if string(got) != vector.Canonical {
				t.Fatalf("canonical mismatch\n got: %s\nwant: %s", got, vector.Canonical)
			}
		})
	}
}

func TestCanonicalJSONRejectsFloats(t *testing.T) {
	if _, err := CanonicalizeRawJSON([]byte(`{"a":1.5}`)); err == nil {
		t.Fatal("expected an error for a fractional number")
	}
	if _, err := CanonicalizeRawJSON([]byte(`{"a":1e3}`)); err == nil {
		t.Fatal("expected an error for exponent notation")
	}
}

func TestCanonicalJSONRejectsTrailingValues(t *testing.T) {
	if _, err := CanonicalizeRawJSON([]byte(`{"a":1}{"b":2}`)); err == nil {
		t.Fatal("expected an error for trailing JSON")
	}
}

func TestCanonicalJSONIsStableForStructs(t *testing.T) {
	m := testManifest("release-1", "0.3.0")
	first, err := m.Canonical()
	if err != nil {
		t.Fatalf("canonical: %v", err)
	}
	second, err := m.Canonical()
	if err != nil {
		t.Fatalf("canonical: %v", err)
	}
	if string(first) != string(second) {
		t.Fatal("canonical output is not deterministic")
	}
	// Pretty printing must not change the signed bytes.
	pretty, err := json.MarshalIndent(m, "", "    ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	fromPretty, err := CanonicalizeRawJSON(pretty)
	if err != nil {
		t.Fatalf("canonicalize pretty: %v", err)
	}
	if string(fromPretty) != string(first) {
		t.Fatal("formatting changed the canonical bytes")
	}
}
