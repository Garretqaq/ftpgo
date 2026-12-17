package protocol

import (
	"bytes"
	"io"
	"unicode/utf8"

	"ftpgo/internal/model"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

func EncodePath(s string, charset model.Charset) string {
	if charset != model.CharsetGBK || s == "" {
		return s
	}
	encoded, _, err := transform.String(simplifiedchinese.GB18030.NewEncoder(), s)
	if err != nil {
		return s
	}
	return encoded
}

func DecodePath(s string, charset model.Charset) string {
	if charset != model.CharsetGBK || s == "" {
		return s
	}
	if utf8.ValidString(s) && isASCIIOnly(s) {
		return s
	}
	r := transform.NewReader(bytes.NewReader([]byte(s)), simplifiedchinese.GB18030.NewDecoder())
	out, err := io.ReadAll(r)
	if err != nil {
		return s
	}
	return string(out)
}

func isASCIIOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
