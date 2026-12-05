package payroll

import (
	"archive/zip"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
)

// Cell is one exported value. Num cells are written as numbers (the text is already an
// exact decimal such as "12345.60", so no float is ever involved).
type Cell struct {
	S   string
	Num bool
}

func T(s string) Cell { return Cell{S: s} }
func N(s string) Cell { return Cell{S: s, Num: true} }

// Rupees formats paise as an exact decimal string.
func Rupees(p int64) string {
	sign := ""
	if p < 0 {
		sign, p = "-", -p
	}
	return fmt.Sprintf("%s%d.%02d", sign, p/100, p%100)
}
func NR(p int64) Cell { return N(Rupees(p)) }

type Table struct {
	Name   string
	Header []string
	Rows   [][]Cell
}

// WriteCSV writes every table in turn, each preceded by its title and separated by a blank line.
func WriteCSV(w io.Writer, tables []Table) error {
	cw := csv.NewWriter(w)
	for i, t := range tables {
		if len(tables) > 1 {
			if i > 0 {
				_ = cw.Write(nil)
			}
			_ = cw.Write([]string{t.Name})
		}
		_ = cw.Write(t.Header)
		for _, r := range t.Rows {
			rec := make([]string, len(r))
			for j, c := range r {
				rec[j] = csvSafe(c)
			}
			_ = cw.Write(rec)
		}
	}
	cw.Flush()
	return cw.Error()
}

// csvSafe neutralises spreadsheet formula injection in text cells.
func csvSafe(c Cell) string {
	if !c.Num && c.S != "" && strings.ContainsRune("=+-@\t\r", rune(c.S[0])) {
		return "'" + c.S
	}
	return c.S
}

func colName(i int) string {
	s := ""
	for i++; i > 0; i = (i - 1) / 26 {
		s = string(rune('A'+(i-1)%26)) + s
	}
	return s
}

func xmlEsc(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;")
	// strip characters XML 1.0 forbids
	return r.Replace(strings.Map(func(c rune) rune {
		if c < 0x20 && c != '\t' && c != '\n' && c != '\r' {
			return -1
		}
		return c
	}, s))
}

// WriteXLSX writes a minimal, valid workbook (one sheet per table) using only the standard library.
func WriteXLSX(w io.Writer, tables []Table) error {
	zw := zip.NewWriter(w)
	put := func(name, body string) error {
		f, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = io.WriteString(f, body)
		return err
	}
	var ct, wbSheets, wbRels strings.Builder
	for i, t := range tables {
		n := i + 1
		fmt.Fprintf(&ct, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, n)
		name := t.Name
		if len(name) > 31 {
			name = name[:31]
		}
		name = strings.NewReplacer(`\`, "-", "/", "-", "?", "", "*", "", "[", "(", "]", ")", ":", "-").Replace(name)
		fmt.Fprintf(&wbSheets, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, xmlEsc(name), n, n)
		fmt.Fprintf(&wbRels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, n, n)
	}
	if err := put("[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>`+ct.String()+`</Types>`); err != nil {
		return err
	}
	if err := put("_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`); err != nil {
		return err
	}
	if err := put("xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>`+wbSheets.String()+`</sheets></workbook>`); err != nil {
		return err
	}
	if err := put("xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`+wbRels.String()+`</Relationships>`); err != nil {
		return err
	}
	for i, t := range tables {
		var sb strings.Builder
		sb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
		row := func(r int, cells []Cell) {
			fmt.Fprintf(&sb, `<row r="%d">`, r)
			for j, c := range cells {
				ref := fmt.Sprintf("%s%d", colName(j), r)
				if c.Num && c.S != "" {
					fmt.Fprintf(&sb, `<c r="%s"><v>%s</v></c>`, ref, xmlEsc(c.S))
				} else {
					fmt.Fprintf(&sb, `<c r="%s" t="inlineStr"><is><t>%s</t></is></c>`, ref, xmlEsc(c.S))
				}
			}
			sb.WriteString(`</row>`)
		}
		hdr := make([]Cell, len(t.Header))
		for j, h := range t.Header {
			hdr[j] = T(h)
		}
		row(1, hdr)
		for k, r := range t.Rows {
			row(k+2, r)
		}
		sb.WriteString(`</sheetData></worksheet>`)
		if err := put(fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1), sb.String()); err != nil {
			return err
		}
	}
	return zw.Close()
}
