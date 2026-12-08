package fileclip

import (
	"encoding/binary"
	"errors"
	"testing"
	"unicode/utf16"
)

func TestBuildDropFiles(t *testing.T) {
	buf := BuildDropFiles([]string{`C:/Users/demo/my file.txt`, `D:\中文\a.ts`})
	if len(buf) < 24 {
		t.Fatalf("buffer too short: %d", len(buf))
	}
	if pFiles := binary.LittleEndian.Uint32(buf[0:4]); pFiles != 20 {
		t.Fatalf("pFiles=%d want 20", pFiles)
	}
	if fWide := binary.LittleEndian.Uint32(buf[16:20]); fWide != 1 {
		t.Fatalf("fWide=%d want 1", fWide)
	}

	raw := buf[20:]
	if len(raw)%2 != 0 {
		t.Fatalf("odd utf16 byte length: %d", len(raw))
	}
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(raw[i*2 : i*2+2])
	}
	if len(units) < 2 || units[len(units)-1] != 0 || units[len(units)-2] != 0 {
		t.Fatalf("missing double-NUL terminator: tail=%v", units[len(units)-2:])
	}

	var decoded []string
	start := 0
	for i, u := range units {
		if u == 0 {
			if i > start {
				decoded = append(decoded, string(utf16.Decode(units[start:i])))
			}
			start = i + 1
		}
	}
	want := []string{`C:\Users\demo\my file.txt`, `D:\中文\a.ts`}
	if len(decoded) != len(want) || decoded[0] != want[0] || decoded[1] != want[1] {
		t.Fatalf("decoded=%q want=%q", decoded, want)
	}
}

func TestBuildFileURIsAndLinuxFormats(t *testing.T) {
	paths := []string{"/home/u/my file#1?.ts", "/home/u/中文/a%b.md"}
	uris := BuildFileURIs(paths)
	wantURIs := []string{
		"file:///home/u/my%20file%231%3F.ts",
		"file:///home/u/%E4%B8%AD%E6%96%87/a%25b.md",
	}
	if len(uris) != len(wantURIs) || uris[0] != wantURIs[0] || uris[1] != wantURIs[1] {
		t.Fatalf("uris=%q want=%q", uris, wantURIs)
	}

	winURIs := BuildFileURIs([]string{`C:\Users\a b\x.txt`})
	if len(winURIs) != 1 || winURIs[0] != "file:///C:/Users/a%20b/x.txt" {
		t.Fatalf("winURIs=%q", winURIs)
	}

	gnomeCopy := BuildGnomeCopiedFiles(paths, false)
	if gnomeCopy != "copy\n"+wantURIs[0]+"\n"+wantURIs[1] {
		t.Fatalf("gnomeCopy=%q", gnomeCopy)
	}
	gnomeCut := BuildGnomeCopiedFiles(paths, true)
	if gnomeCut != "cut\n"+wantURIs[0]+"\n"+wantURIs[1] {
		t.Fatalf("gnomeCut=%q", gnomeCut)
	}

	uriList := BuildURIList(paths)
	if uriList != wantURIs[0]+"\r\n"+wantURIs[1]+"\r\n" {
		t.Fatalf("uriList=%q", uriList)
	}
}

func TestErrUnsupportedWrapsStdlib(t *testing.T) {
	if !errors.Is(ErrUnsupported, errors.ErrUnsupported) {
		t.Fatalf("ErrUnsupported should wrap errors.ErrUnsupported")
	}
}
