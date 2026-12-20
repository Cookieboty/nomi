package nodeproc

import (
	"strings"
	"testing"
)

func TestDecoderHandlesSplitUTF8AcrossChunks(t *testing.T) {
	samples := []string{
		"你好世界！",
		"hello 🎉🚀 world",
		"混合CJK😀测试\nline2",
	}
	for _, want := range samples {
		raw := []byte(want)
		for chunkSize := 1; chunkSize <= 4; chunkSize++ {
			var dec Decoder
			var sb strings.Builder
			for i := 0; i < len(raw); i += chunkSize {
				end := i + chunkSize
				if end > len(raw) {
					end = len(raw)
				}
				sb.WriteString(dec.DecodeStreamChunk(raw[i:end], false))
			}
			sb.WriteString(dec.DecodeStreamChunk(nil, true))
			if got := sb.String(); got != want {
				t.Fatalf("chunkSize=%d: got %q, want %q", chunkSize, got, want)
			}
			if strings.ContainsRune(sb.String(), '\uFFFD') {
				t.Fatalf("chunkSize=%d: unexpected U+FFFD in %q", chunkSize, sb.String())
			}
		}
	}
}
