// Package pdftext reads back the text of a PDF drawn by the payroll renderer, which writes every string in an
// embedded Unicode font (UTF-16BE in the content stream). It is meant for tests: it finds what a page says, it is
// not a general PDF reader.
package pdftext

import (
	"bytes"
	"compress/zlib"
	"io"
	"regexp"
	"strings"
	"unicode/utf16"
)

var streams = regexp.MustCompile(`(?s)stream\r?\n(.*?)\r?\nendstream`)

// Extract returns the text strings of every page, one per line, in drawing order.
func Extract(pdf []byte) string {
	var out strings.Builder
	for _, m := range streams.FindAllSubmatch(pdf, -1) {
		r, err := zlib.NewReader(bytes.NewReader(m[1]))
		if err != nil {
			continue
		}
		content, _ := io.ReadAll(r)
		if !bytes.Contains(content, []byte("BT")) { // a font or an image, not a page
			continue
		}
		for _, s := range literals(content) {
			out.WriteString(decode(s))
			out.WriteByte('\n')
		}
	}
	return out.String()
}

// literals finds the (…) strings of a content stream, resolving the escapes PDF allows in them.
func literals(b []byte) (out [][]byte) {
	for i := 0; i < len(b); i++ {
		if b[i] != '(' {
			continue
		}
		var cur []byte
		depth := 1
		for i++; i < len(b) && depth > 0; i++ {
			c := b[i]
			switch {
			case c == '\\' && i+1 < len(b):
				i++
				switch e := b[i]; {
				case e == 'n':
					cur = append(cur, '\n')
				case e == 'r':
					cur = append(cur, '\r')
				case e == 't':
					cur = append(cur, '\t')
				case e == 'b':
					cur = append(cur, '\b')
				case e == 'f':
					cur = append(cur, '\f')
				case e >= '0' && e <= '7':
					v := int(e - '0')
					for k := 0; k < 2 && i+1 < len(b) && b[i+1] >= '0' && b[i+1] <= '7'; k++ {
						i++
						v = v*8 + int(b[i]-'0')
					}
					cur = append(cur, byte(v))
				case e == '\n' || e == '\r':
					// a line continuation
				default:
					cur = append(cur, e)
				}
			case c == '(':
				depth++
				cur = append(cur, c)
			case c == ')':
				depth--
				if depth > 0 {
					cur = append(cur, c)
				}
			default:
				cur = append(cur, c)
			}
		}
		i--
		out = append(out, cur)
	}
	return out
}

func decode(s []byte) string {
	if len(s)%2 != 0 {
		return string(s)
	}
	u := make([]uint16, len(s)/2)
	for i := range u {
		u[i] = uint16(s[2*i])<<8 | uint16(s[2*i+1])
	}
	return string(utf16.Decode(u))
}
