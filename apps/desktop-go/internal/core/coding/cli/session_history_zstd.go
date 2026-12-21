package cli

import (
	"io"
	"os"

	"github.com/klauspost/compress/zstd"

	util "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
)

// shReadZstdHead 流式解压 .zst / .zstd 文件的前 maxBytes 字节，避免仅为读取会话头部而全量解压数百 MB。
func shReadZstdHead(filePath string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	f, err := os.Open(filePath)
	if err != nil {
		return ""
	}
	defer f.Close()
	dec, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1))
	if err != nil {
		return ""
	}
	defer dec.Close()
	b, err := io.ReadAll(io.LimitReader(dec, int64(maxBytes)))
	if err != nil && len(b) == 0 {
		return ""
	}
	// 不调用 Flush，避免截断点落在多字节 UTF-8 字符中间时产生 U+FFFD。
	var td util.TextDecoder
	return util.UTF16Slice0(td.Decode(b), maxBytes)
}
