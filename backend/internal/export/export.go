// Package export renders a table as an Excel, Word or PDF document.
//
// The Excel and Word files are small enough to be written by hand as zipped
// XML, which keeps heavy office libraries out of the server.
package export

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
)

// Align is the horizontal alignment of a column.
type Align int

const (
	Left Align = iota
	Center
	Right
)

// Column describes one column of the table.
type Column struct {
	Title string
	// Sub is a second header line, such as the maximum score.
	Sub   string
	Align Align
	// Wide columns share the width left by the narrow ones.
	Wide bool
}

// Cell is a value: a number when Num is set, otherwise text.
type Cell struct {
	Text string
	Num  *int
}

func Text(s string) Cell { return Cell{Text: s} }
func Int(n int) Cell     { return Cell{Num: &n} }

func (c Cell) String() string {
	if c.Num != nil {
		return strconv.Itoa(*c.Num)
	}
	return c.Text
}

// Table is a titled table with notes below it.
type Table struct {
	Title    string
	Subtitle []string
	Columns  []Column
	Rows     [][]Cell
	Notes    []string
}

func esc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func zipFiles(files [][2]string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range files {
		w, err := zw.Create(f[0])
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(f[1])); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

const xmlHead = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

// --- Excel ---

func colName(i int) string {
	name := ""
	for i >= 0 {
		name = string(rune('A'+i%26)) + name
		i = i/26 - 1
	}
	return name
}

// Cell styles of the workbook, by index in cellXfs.
const (
	xfPlain = iota
	xfTitle
	xfHead
	xfLeft
	xfCenter
	xfRight
	xfNote
)

func (t Table) XLSX() ([]byte, error) {
	var sh strings.Builder
	sh.WriteString(xmlHead + `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	last := colName(len(t.Columns) - 1)
	headRow := len(t.Subtitle) + 3

	sh.WriteString(fmt.Sprintf(`<sheetViews><sheetView workbookViewId="0"><pane ySplit="%d" topLeftCell="A%d" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews><cols>`, headRow, headRow+1))
	for i, c := range t.Columns {
		width := 8
		for _, r := range t.Rows {
			if n := len([]rune(r[i].String())) + 2; n > width {
				width = n
			}
		}
		if n := len([]rune(c.Title)) + 2; n > width {
			width = n
		}
		if width > 60 {
			width = 60
		}
		sh.WriteString(fmt.Sprintf(`<col min="%d" max="%d" width="%d" customWidth="1"/>`, i+1, i+1, width))
	}
	sh.WriteString(`</cols><sheetData>`)

	text := func(ref string, style int, s string) string {
		return fmt.Sprintf(`<c r="%s" s="%d" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, style, esc(s))
	}
	row := 1
	merges := []string{}
	line := func(style int, s string) {
		sh.WriteString(fmt.Sprintf(`<row r="%d">%s</row>`, row, text("A"+strconv.Itoa(row), style, s)))
		merges = append(merges, fmt.Sprintf(`<mergeCell ref="A%d:%s%d"/>`, row, last, row))
		row++
	}
	line(xfTitle, t.Title)
	for _, s := range t.Subtitle {
		line(xfPlain, s)
	}
	row++ // an empty line before the table

	sh.WriteString(fmt.Sprintf(`<row r="%d" ht="32" customHeight="1">`, row))
	for i, c := range t.Columns {
		title := c.Title
		if c.Sub != "" {
			title += "\n" + c.Sub
		}
		sh.WriteString(text(colName(i)+strconv.Itoa(row), xfHead, title))
	}
	sh.WriteString(`</row>`)
	first := row
	row++
	for _, r := range t.Rows {
		sh.WriteString(fmt.Sprintf(`<row r="%d">`, row))
		for i, c := range r {
			ref := colName(i) + strconv.Itoa(row)
			style := xfLeft + int(t.Columns[i].Align)
			if c.Num != nil {
				sh.WriteString(fmt.Sprintf(`<c r="%s" s="%d"><v>%d</v></c>`, ref, style, *c.Num))
			} else {
				sh.WriteString(text(ref, style, c.Text))
			}
		}
		sh.WriteString(`</row>`)
		row++
	}
	filter := ""
	if len(t.Rows) > 0 {
		filter = fmt.Sprintf(`<autoFilter ref="A%d:%s%d"/>`, first, last, row-1)
	}
	row++
	for _, s := range t.Notes {
		line(xfNote, s)
	}
	sh.WriteString(`</sheetData>` + filter + fmt.Sprintf(`<mergeCells count="%d">%s</mergeCells>`, len(merges), strings.Join(merges, "")))
	sh.WriteString(`<pageMargins left="0.4" right="0.4" top="0.5" bottom="0.5" header="0.3" footer="0.3"/><pageSetup paperSize="9" orientation="landscape" fitToHeight="0"/></worksheet>`)

	border := `<border><left style="thin"/><right style="thin"/><top style="thin"/><bottom style="thin"/><diagonal/></border>`
	styles := xmlHead + `<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` +
		`<fonts count="4"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="14"/><name val="Calibri"/></font>` +
		`<font><b/><sz val="11"/><name val="Calibri"/></font><font><i/><sz val="10"/><name val="Calibri"/></font></fonts>` +
		`<fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill>` +
		`<fill><patternFill patternType="solid"><fgColor rgb="FFE8EAF6"/><bgColor indexed="64"/></patternFill></fill></fills>` +
		`<borders count="2"><border><left/><right/><top/><bottom/><diagonal/></border>` + border + `</borders>` +
		`<cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>` +
		`<cellXfs count="7">` +
		`<xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/>` +
		`<xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/>` +
		`<xf numFmtId="0" fontId="2" fillId="2" borderId="1" xfId="0" applyFont="1" applyFill="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center" wrapText="1"/></xf>` +
		`<xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment horizontal="left"/></xf>` +
		`<xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment horizontal="center"/></xf>` +
		`<xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment horizontal="right"/></xf>` +
		`<xf numFmtId="0" fontId="3" fillId="0" borderId="0" xfId="0" applyFont="1"/>` +
		`</cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`

	return zipFiles([][2]string{
		{"[Content_Types].xml", xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` +
			`<Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>` +
			`<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`},
		{"_rels/.rels", xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", xmlHead + `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
			`<sheets><sheet name="Sheet1" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`},
		{"xl/styles.xml", styles},
		{"xl/worksheets/sheet1.xml", sh.String()},
	})
}

// --- Word ---

// Landscape A4 in twentieths of a point.
const (
	docPageW   = 16838
	docPageH   = 11906
	docMargin  = 720
	docContent = docPageW - 2*docMargin
)

// widths splits total between the columns. Each column needs room for its
// longest text (unit per character); spare room goes mostly to the wide
// columns, and when there is too little, the wide columns give way first.
func (t Table) widths(total, unit float64) []float64 {
	w := make([]float64, len(t.Columns))
	narrow, wide := 0.0, 0.0
	for i, c := range t.Columns {
		n := len([]rune(c.Title))
		if m := len([]rune(c.Sub)); m > n {
			n = m
		}
		for _, r := range t.Rows {
			if m := len([]rune(r[i].String())); m > n {
				n = m
			}
		}
		w[i] = float64(n+2) * unit
		if c.Wide {
			wide += w[i]
		} else {
			narrow += w[i]
		}
	}
	if wide == 0 {
		for i := range w {
			w[i] *= total / narrow
		}
		return w
	}
	k := 1.0
	switch {
	case narrow+wide <= total:
		k = min(1.5, total/(narrow+wide))
	case total-narrow < total/6:
		k = total * 5 / 6 / narrow
	}
	for i, c := range t.Columns {
		if c.Wide {
			w[i] *= (total - narrow*k) / wide
		} else {
			w[i] *= k
		}
	}
	return w
}

func (t Table) DOCX() ([]byte, error) {
	size := 20 // half-points
	if len(t.Columns) > 14 {
		size = 16
	}
	run := func(s string, bold, italic bool, sz int) string {
		props := fmt.Sprintf(`<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, sz, sz)
		if bold {
			props = `<w:b/>` + props
		}
		if italic {
			props = `<w:i/>` + props
		}
		var b strings.Builder
		for i, part := range strings.Split(s, "\n") {
			if i > 0 {
				b.WriteString(`<w:br/>`)
			}
			b.WriteString(`<w:t xml:space="preserve">` + esc(part) + `</w:t>`)
		}
		return `<w:r><w:rPr>` + props + `</w:rPr>` + b.String() + `</w:r>`
	}
	para := func(align, runs string, after int) string {
		return fmt.Sprintf(`<w:p><w:pPr><w:spacing w:before="0" w:after="%d"/><w:jc w:val="%s"/></w:pPr>%s</w:p>`, after, align, runs)
	}
	aligns := map[Align]string{Left: "left", Center: "center", Right: "right"}

	var b strings.Builder
	b.WriteString(xmlHead + `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	b.WriteString(para("left", run(t.Title, true, false, 32), 80))
	for _, s := range t.Subtitle {
		b.WriteString(para("left", run(s, false, false, 22), 40))
	}
	b.WriteString(para("left", "", 80))

	widths := t.widths(docContent, 130)
	b.WriteString(fmt.Sprintf(`<w:tbl><w:tblPr><w:tblW w:w="%d" w:type="dxa"/><w:tblLayout w:type="fixed"/><w:tblBorders>`, docContent))
	for _, side := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		b.WriteString(fmt.Sprintf(`<w:%s w:val="single" w:sz="4" w:space="0" w:color="808080"/>`, side))
	}
	b.WriteString(`</w:tblBorders><w:tblCellMar><w:left w:w="70" w:type="dxa"/><w:right w:w="70" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid>`)
	for _, w := range widths {
		b.WriteString(fmt.Sprintf(`<w:gridCol w:w="%d"/>`, int(w)))
	}
	b.WriteString(`</w:tblGrid>`)
	cell := func(i int, shade bool, content string) string {
		props := fmt.Sprintf(`<w:tcW w:w="%d" w:type="dxa"/>`, int(widths[i]))
		if shade {
			props += `<w:shd w:val="clear" w:color="auto" w:fill="E8EAF6"/><w:vAlign w:val="center"/>`
		}
		return `<w:tc><w:tcPr>` + props + `</w:tcPr>` + content + `</w:tc>`
	}
	b.WriteString(`<w:tr><w:trPr><w:tblHeader/></w:trPr>`)
	for i, c := range t.Columns {
		title := c.Title
		if c.Sub != "" {
			title += "\n" + c.Sub
		}
		b.WriteString(cell(i, true, para("center", run(title, true, false, size), 0)))
	}
	b.WriteString(`</w:tr>`)
	for _, r := range t.Rows {
		b.WriteString(`<w:tr><w:trPr><w:cantSplit/></w:trPr>`)
		for i, c := range r {
			b.WriteString(cell(i, false, para(aligns[t.Columns[i].Align], run(c.String(), false, false, size), 0)))
		}
		b.WriteString(`</w:tr>`)
	}
	b.WriteString(`</w:tbl>`)
	b.WriteString(para("left", "", 80))
	for _, s := range t.Notes {
		b.WriteString(para("left", run(s, false, true, 18), 40))
	}
	b.WriteString(fmt.Sprintf(`<w:sectPr><w:pgSz w:w="%d" w:h="%d" w:orient="landscape"/><w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="400" w:footer="400" w:gutter="0"/></w:sectPr>`,
		docPageW, docPageH, docMargin, docMargin, docMargin, docMargin))
	b.WriteString(`</w:body></w:document>`)

	return zipFiles([][2]string{
		{"[Content_Types].xml", xmlHead + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`},
		{"_rels/.rels", xmlHead + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", b.String()},
	})
}

// --- PDF ---

func (t Table) PDF() ([]byte, error) {
	const margin, pageW = 10.0, 297.0
	pdf := fpdf.New("L", "mm", "A4", "")
	// The Go fonts cover Cyrillic and are compiled into the binary.
	pdf.AddUTF8FontFromBytes("go", "", goregular.TTF)
	pdf.AddUTF8FontFromBytes("go", "B", gobold.TTF)
	pdf.SetMargins(margin, margin, margin)
	pdf.SetAutoPageBreak(true, 12)
	pdf.AliasNbPages("")
	pdf.SetFooterFunc(func() {
		pdf.SetY(-9)
		pdf.SetFont("go", "", 8)
		pdf.SetTextColor(120, 120, 120)
		pdf.CellFormat(0, 5, fmt.Sprintf("%d / {nb}", pdf.PageNo()), "", 0, "R", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	})
	pdf.SetTitle(t.Title, true)
	pdf.SetCellMargin(0.6)

	size := 9.0
	if len(t.Columns) > 14 {
		size = 7.5
	}
	rowH := size * 0.62
	widths := t.widths(pageW-2*margin, size*0.24)
	aligns := map[Align]string{Left: "L", Center: "C", Right: "R"}
	// fit shortens a text that does not fit into its cell.
	fit := func(s string, w float64) string {
		if pdf.GetStringWidth(s) <= w-1.2 {
			return s
		}
		r := []rune(s)
		for len(r) > 1 && pdf.GetStringWidth(string(r)+"…") > w-1.2 {
			r = r[:len(r)-1]
		}
		return string(r) + "…"
	}
	header := func() {
		pdf.SetFont("go", "B", size)
		pdf.SetFillColor(232, 234, 246)
		pdf.SetDrawColor(128, 128, 128)
		x, y := pdf.GetX(), pdf.GetY()
		for i, c := range t.Columns {
			pdf.Rect(x, y, widths[i], 2*rowH, "FD")
			if c.Sub == "" {
				pdf.SetXY(x, y+rowH/2)
				pdf.CellFormat(widths[i], rowH, fit(c.Title, widths[i]), "", 0, "C", false, 0, "")
			} else {
				pdf.SetXY(x, y)
				pdf.CellFormat(widths[i], rowH, fit(c.Title, widths[i]), "", 0, "C", false, 0, "")
				pdf.SetXY(x, y+rowH)
				pdf.CellFormat(widths[i], rowH, fit(c.Sub, widths[i]), "", 0, "C", false, 0, "")
			}
			x += widths[i]
		}
		pdf.SetXY(margin, y+2*rowH)
		pdf.SetFont("go", "", size)
	}

	pdf.AddPage()
	pdf.SetFont("go", "B", 15)
	pdf.MultiCell(0, 7, t.Title, "", "L", false)
	pdf.SetFont("go", "", 10)
	for _, s := range t.Subtitle {
		pdf.MultiCell(0, 5, s, "", "L", false)
	}
	pdf.Ln(3)
	header()
	_, pageH := pdf.GetPageSize()
	for _, r := range t.Rows {
		if pdf.GetY()+rowH > pageH-12 {
			pdf.AddPage()
			header()
		}
		for i, c := range r {
			pdf.CellFormat(widths[i], rowH, fit(c.String(), widths[i]), "1", 0, aligns[t.Columns[i].Align], false, 0, "")
		}
		pdf.Ln(rowH)
	}
	pdf.Ln(3)
	pdf.SetFont("go", "", 8)
	pdf.SetTextColor(90, 90, 90)
	for _, s := range t.Notes {
		pdf.MultiCell(0, 4, s, "", "L", false)
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
