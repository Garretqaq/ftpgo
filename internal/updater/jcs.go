package updater

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"unicode/utf16"
)

// CanonicalJSON serialises v using the RFC 8785 (JSON Canonicalization Scheme)
// rules the update protocol signs over.
//
// Deliberate restriction: only integer numbers are supported. The manifest
// schema has no fractional or exponent values, and refusing them keeps the Go
// verifier and the publishing script bit-for-bit identical instead of relying
// on floating point formatting.
func CanonicalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	if err := writeCanonical(&buf, v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// CanonicalizeRawJSON decodes raw JSON and re-encodes it canonically. This is
// what both the client and the release tooling sign: the on-disk manifest may
// be pretty printed, but the signed bytes never depend on formatting.
func CanonicalizeRawJSON(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, newErrorf(CodeManifestInvalid, "manifest is not valid JSON: %v", err).WithCause(err)
	}
	if dec.More() {
		return nil, newErrorf(CodeManifestInvalid, "manifest contains trailing JSON values")
	}
	return CanonicalJSON(v)
}

func writeCanonical(buf *bytes.Buffer, v any) error {
	switch val := v.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		if val {
			buf.WriteString("true")
		} else {
			buf.WriteString("false")
		}
	case string:
		writeCanonicalString(buf, val)
	case json.Number:
		lit := val.String()
		if !isIntegerLiteral(lit) {
			return newErrorf(CodeManifestInvalid, "canonical JSON only supports integers, got %q", lit)
		}
		n, err := strconv.ParseInt(lit, 10, 64)
		if err != nil {
			return newErrorf(CodeManifestInvalid, "integer %q is out of range", lit)
		}
		buf.WriteString(strconv.FormatInt(n, 10))
	case float64:
		return newErrorf(CodeManifestInvalid, "canonical JSON only supports integers, got a float")
	case int:
		buf.WriteString(strconv.Itoa(val))
	case int64:
		buf.WriteString(strconv.FormatInt(val, 10))
	case []any:
		buf.WriteByte('[')
		for i, item := range val {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonical(buf, item); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case map[string]any:
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sortKeysRFC8785(keys)
		buf.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeCanonicalString(buf, k)
			buf.WriteByte(':')
			if err := writeCanonical(buf, val[k]); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	default:
		// Fall back to a JSON round trip so typed structs (manifest models) can
		// be canonicalised directly.
		raw, err := json.Marshal(v)
		if err != nil {
			return newErrorf(CodeManifestInvalid, "cannot encode value: %v", err).WithCause(err)
		}
		return CanonicalizeInto(buf, raw)
	}
	return nil
}

// CanonicalizeInto decodes raw JSON and appends its canonical form to buf.
func CanonicalizeInto(buf *bytes.Buffer, raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return newErrorf(CodeManifestInvalid, "value is not valid JSON: %v", err).WithCause(err)
	}
	return writeCanonical(buf, v)
}

func isIntegerLiteral(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '-' {
		i = 1
		if len(s) == 1 {
			return false
		}
	}
	for ; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// sortKeysRFC8785 orders object keys by their UTF-16 code units, as RFC 8785
// requires (plain byte ordering differs for supplementary characters).
func sortKeysRFC8785(keys []string) {
	sort.Slice(keys, func(i, j int) bool { return lessUTF16(keys[i], keys[j]) })
}

func lessUTF16(a, b string) bool {
	au, bu := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(au) && i < len(bu); i++ {
		if au[i] != bu[i] {
			return au[i] < bu[i]
		}
	}
	return len(au) < len(bu)
}

// writeCanonicalString escapes a JSON string exactly like RFC 8785 / Python's
// json.dumps(ensure_ascii=False): short escapes for the named control
// characters, \u00xx (lowercase) for the rest, raw UTF-8 otherwise and no HTML
// escaping (<, >, & stay literal).
func writeCanonicalString(buf *bytes.Buffer, s string) {
	const hex = "0123456789abcdef"
	buf.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			if r < 0x20 {
				buf.WriteString(`\u00`)
				buf.WriteByte(hex[(r>>4)&0xf])
				buf.WriteByte(hex[r&0xf])
				continue
			}
			buf.WriteString(string(r))
		}
	}
	buf.WriteByte('"')
}
