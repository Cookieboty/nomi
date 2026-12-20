package igtools

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/ai/bundleigbase/tools"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/i18n"
	"github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/core/workspace/desktop"
	u "github.com/Cookieboty/nomi-ai/apps/desktop-go/internal/jsutil"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

func isOfficeASCIIWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9')
}

func containsASCIIWord(haystack, word string) bool {
	start := 0
	for {
		idx := strings.Index(haystack[start:], word)
		if idx < 0 {
			return false
		}
		pos := start + idx
		end := pos + len(word)
		leftOK := pos == 0 || !isOfficeASCIIWordByte(haystack[pos-1])
		rightOK := end == len(haystack) || !isOfficeASCIIWordByte(haystack[end])
		if leftOK && rightOK {
			return true
		}
		start = pos + len(word)
	}
}

func userMentionsOfficeDest(userText, dest string) bool {
	lower := strings.ToLower(strings.TrimSpace(userText))
	if lower == "" {
		return false
	}
	switch dest {
	case "desktop":
		return strings.Contains(lower, "桌面") || containsASCIIWord(lower, "desktop")
	case "downloads":
		return strings.Contains(lower, "下载") || containsASCIIWord(lower, "downloads") || containsASCIIWord(lower, "download")
	case "documents":
		return strings.Contains(lower, "我的文档") || strings.Contains(lower, "文档目录") || strings.Contains(lower, "文档文件夹") || containsASCIIWord(lower, "documents")
	default:
		return false
	}
}

func officeDestFolderName(dest string) (string, bool) {
	switch dest {
	case "desktop":
		return "Desktop", true
	case "downloads":
		return "Downloads", true
	case "documents":
		return "Documents", true
	default:
		return "", false
	}
}

func isValidOfficeFilename(filename string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(filename))
	if filename == "" ||
		!filepath.IsLocal(filename) ||
		strings.ContainsAny(filename, "/\\:\x00") ||
		filepath.Base(filename) != filename ||
		strings.HasPrefix(filename, ".") ||
		len(filename) > 200 ||
		(ext != ".docx" && ext != ".xlsx" && ext != ".pdf") {
		return "", false
	}
	return ext, true
}

func (k *deskKit) officeTool() tools.Definition {
	return tools.Definition{Name: "office_create", Description: "Create a new document (.docx, .xlsx or .pdf). Use destination=\"desktop\", \"downloads\", \"documents\", \"scratch\", or \"project\" (default). filename must be a plain basename with no slashes. Use plain text with line breaks, or tab-separated rows for Excel. Never overwrite.", Input: schema(`{"type":"object","properties":{"filename":{"type":"string","maxLength":128},"text":{"type":"string","minLength":1,"maxLength":60000},"projectId":{"type":"string","maxLength":120},"destination":{"type":"string","enum":["project","desktop","downloads","documents","scratch"]}},"required":["filename","text"],"additionalProperties":false}`), Relevant: func(t tools.Turn) bool { return isManualBotTurn(t) || gateFiles.MatchString(t.ConvoText) }, Execute: func(ctx context.Context, in any, ec tools.ExecContext) (any, error) {
		o, ok := in.(*u.Obj)
		if !ok {
			return fail("invalid_args", i18n.T("ui.bots.office-grant")), nil
		}
		filename, text, reqProj := str0(o, "filename"), str0(o, "text"), strings.TrimSpace(str0(o, "projectId"))
		dest := strings.ToLower(strings.TrimSpace(str0(o, "destination")))
		return k.runAs(sourceOf(ctx), "office_create", u.NewObj("filename", filename, "destination", dest), func() (any, string, error) {
			bad := func() error { return toolErr("invalid_args", i18n.T("ui.bots.office-grant")) }
			ext, validName := isValidOfficeFilename(filename)
			if !validName || len(text) == 0 || len(text) > 180000 {
				return nil, "", bad()
			}

			if folderName, isUserFolder := officeDestFolderName(dest); isUserFolder {
				if prov, hasProv := desktop.ProvenanceFrom(ctx); hasProv && (prov.Tainted || (prov.RootKind != desktop.ProvenanceUserChat && prov.RootKind != desktop.ProvenanceBotManual)) {
					return nil, "", toolErr("outside_scope", i18n.T("ui.bots.office-grant"))
				}
				if bg := desktop.BackgroundFrom(ctx); bg != nil && bg.Tainted {
					return nil, "", toolErr("outside_scope", i18n.T("ui.bots.office-grant"))
				}
				if k.d.Broker != nil && k.d.Broker.IsTainted(sig(ctx)) {
					return nil, "", toolErr("outside_scope", i18n.T("ui.bots.office-grant"))
				}
				home, err := k.userHomeDir()
				if err != nil || strings.TrimSpace(home) == "" {
					return nil, "", toolErr("internal_error", i18n.T("ui.bots.office-grant"))
				}
				dir := filepath.Join(home, folderName)
				st, err := os.Stat(dir)
				if err != nil || !st.IsDir() {
					return nil, "", toolErr("outside_scope", i18n.T("ui.bots.office-grant"))
				}
				realDir, err := filepath.EvalSymlinks(dir)
				if err != nil {
					return nil, "", toolErr("outside_scope", i18n.T("ui.bots.office-grant"))
				}
				targetReal := filepath.Join(realDir, filename)
				if _, err = os.Lstat(targetReal); !os.IsNotExist(err) {
					return nil, "", bad()
				}
				data, err := officeBytes(ext, strings.ReplaceAll(text, "\r\n", "\n"))
				if err != nil {
					return nil, "", err
				}
				uText := turnUserText(ctx)
				var force *struct{ Dialog bool }
				if !userMentionsOfficeDest(uText, dest) {
					force = &struct{ Dialog bool }{Dialog: true}
				}
				decision, err := k.confirmFor(ctx, "office_create", i18n.T("ui.bots.office-create-at", filename, folderName), u.NewObj("path", targetReal, "destination", dest), strp(u.UTF16Slice0(text, 600)), force, desktop.Workspace{}, uText)
				if err != nil {
					return nil, "", err
				}
				recheckDir, err := filepath.EvalSymlinks(dir)
				if ctx.Err() != nil || err != nil || recheckDir != realDir {
					return nil, "", bad()
				}
				if _, err = os.Lstat(targetReal); !os.IsNotExist(err) {
					return nil, "", bad()
				}
				if err = writeExcl(targetReal, string(data)); err != nil {
					return nil, "", err
				}
				undo := k.d.Journal.Record("office_create", filename, []desktop.InverseOp{{Op: "trash", Path: targetReal}})
				return u.NewObj("path", targetReal, "bytes", len(data), "undoId", undo.ID), decision, nil
			}

			var ws desktop.Workspace
			scratch := scratchDirFromContext(ctx)
			if dest == "scratch" {
				if scratch == "" {
					return nil, "", bad()
				}
				ws = desktop.Workspace{Primary: scratch}
			} else if reqProj != "" {
				if prov, ok := desktop.ProvenanceFrom(ctx); ok && !prov.AllowsProject(reqProj) {
					return nil, "", toolErr("outside_scope", i18n.T("ui.bots.office-grant"))
				}
				ws = k.workspaceForProject(ctx, reqProj)
			} else {
				ws = k.workspace(ctx, ec)
				if dest == "" && ws.ProjectID == "" && scratch != "" {
					ws = desktop.Workspace{Primary: scratch}
				}
			}
			if ws.Empty() {
				return nil, "", bad()
			}
			path := filepath.Join(ws.Primary, filename)
			g, err := k.guard(ctx, path, "write", true, ws)
			if err != nil {
				return nil, "", err
			}
			if g.Exists || !g.inWorkspace {
				return nil, "", bad()
			}
			data, err := officeBytes(ext, strings.ReplaceAll(text, "\r\n", "\n"))
			if err != nil {
				return nil, "", err
			}
			decision, err := k.confirm(ctx, "office_create", i18n.T("ui.bots.office-create", filename), u.NewObj("path", g.Real), strp(u.UTF16Slice0(text, 600)), nil, ws)
			if err != nil {
				return nil, "", err
			}
			check, err := k.guard(ctx, path, "write", true, ws)
			if err != nil {
				return nil, "", err
			}
			if ctx.Err() != nil || check.Exists || !check.inWorkspace || check.Real != g.Real {
				return nil, "", bad()
			}
			if err = writeExcl(g.Real, string(data)); err != nil {
				return nil, "", err
			}
			undo := k.d.Journal.Record("office_create", filename, []desktop.InverseOp{{Op: "trash", Path: g.Real}})
			return u.NewObj("path", g.Real, "bytes", len(data), "undoId", undo.ID), decision, nil
		}), nil
	}}
}

// Text-only OOXML. Cells are literal strings even if they start with '='.
func officeBytes(ext, text string) ([]byte, error) {
	if ext == ".pdf" {
		return textPDF(text), nil
	}
	const rel = `http://schemas.openxmlformats.org/officeDocument/2006/relationships/`
	const relationships = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="` + rel
	const content = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/>`
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	var writeErr error
	part := func(path, body string) {
		if writeErr != nil {
			return
		}
		f, e := z.Create(path)
		if e == nil {
			_, e = f.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>` + body))
		}
		writeErr = e
	}
	var b strings.Builder
	if ext == ".docx" {
		part("[Content_Types].xml", content+`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`)
		part("_rels/.rels", relationships+`officeDocument" Target="word/document.xml"/></Relationships>`)
		b.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
		for _, line := range strings.Split(text, "\n") {
			b.WriteString(`<w:p><w:r><w:t xml:space="preserve">`)
			xml.EscapeText(&b, []byte(line))
			b.WriteString(`</w:t></w:r></w:p>`)
		}
		part("word/document.xml", b.String()+`</w:body></w:document>`)
	} else {
		const ns = `http://schemas.openxmlformats.org/spreadsheetml/2006/main`
		part("[Content_Types].xml", content+`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`)
		part("_rels/.rels", relationships+`officeDocument" Target="xl/workbook.xml"/></Relationships>`)
		part("xl/workbook.xml", `<workbook xmlns="`+ns+`" xmlns:r="`+strings.TrimSuffix(rel, "/")+`"><sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>`)
		part("xl/_rels/workbook.xml.rels", relationships+`worksheet" Target="worksheets/sheet1.xml"/></Relationships>`)
		b.WriteString(`<worksheet xmlns="` + ns + `"><sheetFormatPr defaultColWidth="22" defaultRowHeight="16"/><sheetData>`)
		for row, line := range strings.Split(text, "\n") {
			fmt.Fprintf(&b, `<row r="%d">`, row+1)
			for col, value := range strings.Split(line, "\t") {
				if col >= 16384 || u.UTF16Len(value) > 32767 {
					return nil, toolErr("invalid_args", i18n.T("ui.bots.office-grant"))
				}
				letters := ""
				for i := col + 1; i > 0; i = (i - 1) / 26 {
					letters = string(rune('A'+(i-1)%26)) + letters
				}
				fmt.Fprintf(&b, `<c r="%s%d" t="inlineStr"><is><t xml:space="preserve">`, letters, row+1)
				xml.EscapeText(&b, []byte(value))
				b.WriteString(`</t></is></c>`)
			}
			b.WriteString(`</row>`)
		}
		part("xl/worksheets/sheet1.xml", b.String()+`</sheetData></worksheet>`)
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return data.Bytes(), writeErr
}

// Paginated A4 text using the standard Simplified Chinese CID font mapping.
func textPDF(text string) []byte {
	var lines []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\t", "    "), "\n") {
		rs := []rune(line)
		for len(rs) > 40 {
			lines = append(lines, string(rs[:40]))
			rs = rs[40:]
		}
		lines = append(lines, string(rs))
	}
	objects := []string{`<< /Type /Catalog /Pages 2 0 R >>`, "", `<< /Type /Font /Subtype /Type0 /BaseFont /STSong-Light /Encoding /UniGB-UCS2-H /ToUnicode 6 0 R /DescendantFonts [4 0 R] >>`, `<< /Type /Font /Subtype /CIDFontType0 /BaseFont /STSong-Light /CIDSystemInfo << /Registry (Adobe) /Ordering (GB1) /Supplement 4 >> /FontDescriptor 5 0 R >>`, `<< /Type /FontDescriptor /FontName /STSong-Light /Flags 6 /FontBBox [-25 -254 1000 880] /ItalicAngle 0 /Ascent 880 /Descent -120 /CapHeight 700 /StemV 80 >>`}
	const mapping = `/CIDInit /ProcSet findresource begin
12 dict begin
begincmap
/CIDSystemInfo << /Registry (Adobe) /Ordering (UCS) /Supplement 0 >> def
/CMapName /Adobe-Identity-UCS def
/CMapType 2 def
1 begincodespacerange
<0000> <FFFF>
endcodespacerange
2 beginbfrange
<0000> <D7FF> <0000>
<E000> <FFFF> <E000>
endbfrange
endcmap
CMapName currentdict /CMap defineresource pop
end end
`
	objects = append(objects, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(mapping), mapping))
	var kids, buf strings.Builder
	pages := 0
	for len(lines) > 0 {
		n := min(40, len(lines))
		page := len(objects) + 1
		pages++
		fmt.Fprintf(&kids, "%d 0 R ", page)
		var stream strings.Builder
		stream.WriteString("BT /F1 12 Tf 52 785 Td 18 TL\n")
		for _, line := range lines[:n] {
			stream.WriteByte('<')
			for _, unit := range utf16.Encode([]rune(line)) {
				fmt.Fprintf(&stream, "%04X", unit)
			}
			stream.WriteString("> Tj T*\n")
		}
		stream.WriteString("ET\n")
		lines = lines[n:]
		objects = append(objects, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", page+1), fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", stream.Len(), stream.String()))
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids.String(), pages)
	buf.WriteString("%PDF-1.4\n")
	offsets := []int{}
	for n, o := range objects {
		offsets = append(offsets, buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", n+1, o)
	}
	xref := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, pos := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", pos)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return []byte(buf.String())
}
