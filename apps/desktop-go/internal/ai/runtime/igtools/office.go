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
	"path/filepath"
	"strings"
	"unicode/utf16"
)

func (k *deskKit) officeTool() tools.Definition {
	return tools.Definition{Name: "office_create", Description: "Create a new document in the authorized project. filename is a basename ending .docx, .xlsx or .pdf. Use plain text with line breaks, or tab-separated rows for Excel. Never overwrite.", Input: schema(`{"type":"object","properties":{"filename":{"type":"string","maxLength":128},"text":{"type":"string","minLength":1,"maxLength":60000},"projectId":{"type":"string","maxLength":120}},"required":["filename","text"],"additionalProperties":false}`), Relevant: func(t tools.Turn) bool { return isManualBotTurn(t) || gateFiles.MatchString(t.ConvoText) }, Execute: func(ctx context.Context, in any, ec tools.ExecContext) (any, error) {
		o, ok := in.(*u.Obj)
		if !ok {
			return fail("invalid_args", i18n.T("ui.bots.office-grant")), nil
		}
		filename, text, reqProj := str0(o, "filename"), str0(o, "text"), strings.TrimSpace(str0(o, "projectId"))
		return k.runAs(sourceOf(ctx), "office_create", u.NewObj("filename", filename), func() (any, string, error) {
			if prov, ok := desktop.ProvenanceFrom(ctx); ok && reqProj != "" && !prov.AllowsProject(reqProj) {
				return nil, "", toolErr("outside_scope", i18n.T("ui.bots.office-grant"))
			}
			var ws desktop.Workspace
			if reqProj != "" {
				ws = k.workspaceForProject(ctx, reqProj)
			} else {
				ws = k.workspace(ctx, ec)
			}
			ext := strings.ToLower(filepath.Ext(filename))
			bad := func() error { return toolErr("invalid_args", i18n.T("ui.bots.office-grant")) }
			if ws.Empty() || !filepath.IsLocal(filename) || strings.ContainsAny(filename, "/\\:\x00") || len(filename) > 200 || len(text) == 0 || len(text) > 180000 || (ext != ".docx" && ext != ".xlsx" && ext != ".pdf") {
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
