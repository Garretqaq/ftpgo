package protocol_test

import (
	"testing"

	"ftpgo/internal/model"
	"ftpgo/internal/protocol"
)

func TestCharset_EncodeDecode(t *testing.T) {
	src := "/数据备份/测试文档.txt"

	// UTF-8 passthrough
	if got := protocol.EncodePath(src, model.CharsetUTF8); got != src {
		t.Fatalf("UTF8 encode mismatch: got %q", got)
	}
	if got := protocol.DecodePath(src, model.CharsetUTF8); got != src {
		t.Fatalf("UTF8 decode mismatch: got %q", got)
	}

	// GBK roundtrip must differ from UTF-8 bytes and decode back identically
	gbkBytes := protocol.EncodePath(src, model.CharsetGBK)
	if gbkBytes == src {
		t.Fatalf("expected GBK encoded string to differ from UTF-8")
	}
	if decoded := protocol.DecodePath(gbkBytes, model.CharsetGBK); decoded != src {
		t.Fatalf("GBK roundtrip mismatch: got %q want %q", decoded, src)
	}
}
