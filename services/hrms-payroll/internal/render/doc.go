package render

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"
)

// Every document is drawn in DejaVu Sans Condensed, embedded here: the standard PDF fonts have no rupee sign (₹) and
// cannot show a name written outside Latin-1. The fonts are free to embed; see fonts/LICENSE-DejaVu.txt.
//
//go:embed fonts/DejaVuSansCondensed.ttf
var fontRegular []byte

//go:embed fonts/DejaVuSansCondensed-Bold.ttf
var fontBold []byte

//go:embed fonts/DejaVuSansCondensed-Oblique.ttf
var fontItalic []byte

const family = "dv"

var (
	ink   = [3]int{20, 20, 20}
	grey  = [3]int{100, 100, 100}
	faint = [3]int{120, 120, 120}
	blue  = [3]int{30, 64, 175}
	wash  = [3]int{238, 242, 255}
)

// doc is an A4 document with the page furniture every payroll PDF shares: a running header on the pages after the
// first, a footer with the page number, and rows whose text wraps instead of running into its neighbour.
type doc struct {
	*fpdf.Fpdf
	left, w float64 // left margin and usable width, in mm
	// onBreak redraws the heading of the table being drawn when a row starts a new page.
	onBreak func()
}

// newDoc starts a document. running is the line shown at the top of the continuation pages, footer the line at the
// bottom of every page.
func newDoc(orient, title, creatorFor, running, footer string) *doc {
	pdf := fpdf.New(orient, "mm", "A4", "")
	margin := 14.0
	if orient == "L" {
		margin = 10
	}
	pdf.SetMargins(margin, margin, margin)
	pdf.SetAutoPageBreak(true, 18)
	pdf.AddUTF8FontFromBytes(family, "", fontRegular)
	pdf.AddUTF8FontFromBytes(family, "B", fontBold)
	pdf.AddUTF8FontFromBytes(family, "I", fontItalic)
	pdf.SetTitle(title, true)
	pdf.SetSubject(creatorFor, true)
	pdf.SetCreator("HRMS Payroll", true)
	pdf.AliasNbPages("{nb}")
	pw, _ := pdf.GetPageSize()
	d := &doc{Fpdf: pdf, left: margin, w: pw - 2*margin}
	pdf.SetHeaderFunc(func() {
		if pdf.PageNo() == 1 {
			return
		}
		pdf.SetXY(d.left, 8)
		d.font("I", 8, faint)
		pdf.CellFormat(d.w, 5, running, "B", 1, "L", false, 0, "")
		pdf.SetY(18)
	})
	pdf.SetFooterFunc(func() {
		pdf.SetXY(d.left, -13)
		d.font("I", 7.5, faint)
		pdf.CellFormat(d.w-30, 4, footer, "", 0, "L", false, 0, "")
		pdf.CellFormat(30, 4, fmt.Sprintf("Page %d of {nb}", pdf.PageNo()), "", 0, "R", false, 0, "")
	})
	pdf.AddPage()
	return d
}

// font sets style ("", "B" or "I"), size in points and text colour.
func (d *doc) font(style string, size float64, rgb [3]int) {
	d.SetFont(family, style, size)
	d.SetTextColor(rgb[0], rgb[1], rgb[2])
}

func (d *doc) fill(rgb [3]int) { d.SetFillColor(rgb[0], rgb[1], rgb[2]) }

// need starts a new page when h mm would not fit under the current line, redrawing the table heading if one is open.
func (d *doc) need(h float64) {
	_, ph := d.GetPageSize()
	_, bottom := d.GetAutoPageBreak()
	if d.GetY()+h <= ph-bottom {
		return
	}
	d.AddPage()
	if d.onBreak != nil {
		d.onBreak()
	}
}

// cell is one column of a row.
type cell struct {
	w     float64
	text  string
	align string // "L" (default), "R" or "C"
	style string
	size  float64 // points, default 9
	rgb   [3]int  // default ink
}

func (c cell) fontSize() float64 {
	if c.size == 0 {
		return 9
	}
	return c.size
}

func (c cell) colour() [3]int {
	if c.rgb == ([3]int{}) {
		return ink
	}
	return c.rgb
}

// lines splits the cell text to the cell width in its own font; an empty cell is one empty line.
func (d *doc) lines(c cell) []string {
	d.font(c.style, c.fontSize(), c.colour())
	var out []string
	for _, para := range strings.Split(c.text, "\n") {
		out = append(out, d.SplitText(para, c.w)...)
	}
	if len(out) == 0 {
		out = []string{""}
	}
	return out
}

// row draws cells side by side, each wrapping inside its own width; the row is as tall as its tallest cell and is
// never cut by a page break. lh is the height of one line. underline draws a rule under the row.
func (d *doc) row(lh float64, underline bool, cells ...cell) {
	wrapped := make([][]string, len(cells))
	most := 1
	for i, c := range cells {
		wrapped[i] = d.lines(c)
		most = max(most, len(wrapped[i]))
	}
	h := lh * float64(most)
	d.need(h)
	x0, y0 := d.left, d.GetY()
	x := x0
	for i, c := range cells {
		d.font(c.style, c.fontSize(), c.colour())
		for j, l := range wrapped[i] {
			d.SetXY(x, y0+float64(j)*lh)
			d.CellFormat(c.w, lh, l, "", 0, c.align, false, 0, "")
		}
		x += c.w
	}
	if underline {
		d.SetDrawColor(210, 210, 210)
		d.Line(x0, y0+h, x, y0+h)
	}
	d.SetXY(x0, y0+h)
	d.font("", 9, ink)
}

// band is a filled heading: the first text large, the rest small, each wrapped to the width.
func (d *doc) band(rgb [3]int, title string, size float64, sub string) {
	tl := d.lines(cell{w: d.w - 4, text: title, style: "B", size: size})
	var sl []string
	if sub != "" {
		sl = d.lines(cell{w: d.w - 4, text: sub, size: 8.5})
	}
	th, sh := size*0.5, 4.6
	h := 3 + th*float64(len(tl)) + sh*float64(len(sl)) + 1.5
	d.need(h)
	x, y := d.left, d.GetY()
	d.fill(rgb)
	d.Rect(x, y, d.w, h, "F")
	y += 2
	d.font("B", size, [3]int{255, 255, 255})
	for _, l := range tl {
		d.SetXY(x+2, y)
		d.CellFormat(d.w-4, th, l, "", 0, "L", false, 0, "")
		y += th
	}
	d.font("", 8.5, [3]int{255, 255, 255})
	for _, l := range sl {
		d.SetXY(x+2, y+1)
		d.CellFormat(d.w-4, sh, l, "", 0, "L", false, 0, "")
		y += sh
	}
	d.SetXY(x, y+3)
	d.font("", 9, ink)
}

// heading is a lightly shaded bar that names a section of the page.
func (d *doc) heading(text string, textRGB [3]int) {
	d.need(10)
	d.fill(wash)
	d.font("B", 9.5, textRGB)
	d.CellFormat(d.w, 7, text, "", 1, "L", true, 0, "")
	d.font("", 9, ink)
}

// total is a bold line with a figure at its right edge, on a filled bar when bar is set.
func (d *doc) total(label, amount string, bar bool) {
	d.need(10)
	rgb := ink
	if bar {
		d.fill(blue)
		rgb = [3]int{255, 255, 255}
	}
	d.font("B", 11, rgb)
	d.CellFormat(d.w/2, 9, "  "+label, "", 0, "L", bar, 0, "")
	d.CellFormat(d.w/2, 9, amount+"  ", "", 1, "R", bar, 0, "")
	d.font("", 9, ink)
}

// ellipsize cuts s, in the current font, until it fits maxW mm, marking the cut with an ellipsis.
func (d *doc) ellipsize(maxW float64, s string) string {
	if d.GetStringWidth(s) <= maxW {
		return s
	}
	r := []rune(s)
	for len(r) > 1 && d.GetStringWidth(string(r)+"…") > maxW {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// pairs lays out label/value pairs left to right, starting a new line when the next pair would pass the right
// margin; label grey, value bold. A value too long for a whole line is cut with an ellipsis.
func (d *doc) pairs(pairs ...string) {
	x := d.left
	d.need(6)
	y := d.GetY()
	for i := 0; i+1 < len(pairs); i += 2 {
		d.font("", 8.5, grey)
		lw := d.GetStringWidth(pairs[i]) + 2.5
		d.font("B", 8.5, ink)
		val := d.ellipsize(d.w-lw-6, pairs[i+1])
		vw := d.GetStringWidth(val) + 6
		if x > d.left && x+lw+vw > d.left+d.w {
			d.SetY(y + 5.4)
			d.need(5.4)
			x, y = d.left, d.GetY()
		}
		d.font("", 8.5, grey)
		d.SetXY(x, y)
		d.CellFormat(lw, 5.2, pairs[i], "", 0, "L", false, 0, "")
		d.font("B", 8.5, ink)
		d.CellFormat(vw, 5.2, val, "", 0, "L", false, 0, "")
		x += lw + vw
	}
	d.SetXY(d.left, y+5.4)
}
