package parse

import (
	"io"
	"unicode/utf16"

	"github.com/ledongthuc/pdf"
)

const maxPDFStreamBytes = 16 << 20

func compositeEncoding(enc pdf.Value, hasUnicodeMap bool) *pdfjsCMap {
	switch enc.Kind() {
	case pdf.Name:
		name := enc.Name()
		// UniGB-UCS2-H / UniGB-UCS2-V use two-byte codes. Only use them for
		// extraction when the file supplies its own non-empty ToUnicode mapping.
		if name == "Identity-H" || name == "Identity-V" ||
			((name == "UniGB-UCS2-H" || name == "UniGB-UCS2-V") && hasUnicodeMap) {
			vertical := name == "Identity-V" || name == "UniGB-UCS2-V"
			return &pdfjsCMap{identity: true, builtIn: true, vertical: vertical, ranges: [4][]uint32{nil, {0, 0xffff}}}
		}
	case pdf.Stream:
		if b, ok := readAllValue(enc); ok {
			return parseCMapStream(b)
		}
	}
	return nil
}

func hasStreamBytes(v pdf.Value) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	rc := v.Reader()
	defer rc.Close()
	var buf [1]byte
	n, err := io.ReadFull(io.LimitReader(rc, 1), buf[:])
	return n > 0 && (err == nil || err == io.EOF)
}

func validCIDRange(start, end int) bool {
	return start >= 0 && start <= end && end <= 0xffff
}

func decodeUTF16BE(s []byte) string {
	if len(s)%2 != 0 {
		s = append([]byte{0}, s...)
	}
	u16 := make([]uint16, 0, len(s)/2)
	for i := 0; i+1 < len(s); i += 2 {
		u16 = append(u16, uint16(s[i])<<8|uint16(s[i+1]))
	}
	return string(utf16.Decode(u16))
}
