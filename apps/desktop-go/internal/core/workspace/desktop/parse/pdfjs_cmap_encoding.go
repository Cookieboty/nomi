package parse

import "github.com/ledongthuc/pdf"

func compositeEncoding(enc pdf.Value, hasUnicodeMap bool) *pdfjsCMap {
	switch enc.Kind() {
	case pdf.Name:
		name := enc.Name()
		// UniGB-UCS2-H uses two-byte codes. Only use them for extraction
		// when the file supplies its own ToUnicode mapping.
		if name == "Identity-H" || name == "Identity-V" || (name == "UniGB-UCS2-H" && hasUnicodeMap) {
			return &pdfjsCMap{identity: true, builtIn: true, vertical: name == "Identity-V", ranges: [4][]uint32{nil, {0, 0xffff}}}
		}
	case pdf.Stream:
		if b, ok := readAllValue(enc); ok {
			return parseCMapStream(b)
		}
	}
	return nil
}
