package render

import (
	"fmt"
	"strings"
)

func inr(p int64) string {
	neg := p < 0
	if neg {
		p = -p
	}
	r, ps := p/100, p%100
	s := fmt.Sprintf("%d", r)
	if len(s) > 3 {
		head, tail := s[:len(s)-3], s[len(s)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		if head != "" {
			parts = append([]string{head}, parts...)
		}
		s = strings.Join(parts, ",") + "," + tail
	}
	s = fmt.Sprintf("%s.%02d", s, ps)
	if neg {
		return "-" + s
	}
	return s
}

var ones = []string{"", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten", "Eleven", "Twelve", "Thirteen", "Fourteen", "Fifteen", "Sixteen", "Seventeen", "Eighteen", "Nineteen"}
var tens = []string{"", "", "Twenty", "Thirty", "Forty", "Fifty", "Sixty", "Seventy", "Eighty", "Ninety"}

func below100(n int64) string {
	if n < 20 {
		return ones[n]
	}
	s := tens[n/10]
	if n%10 > 0 {
		s += " " + ones[n%10]
	}
	return s
}

func below1000(n int64) string {
	switch {
	case n >= 100 && n%100 == 0:
		return ones[n/100] + " Hundred"
	case n >= 100:
		return ones[n/100] + " Hundred " + below100(n%100)
	}
	return below100(n)
}

// amountInWords writes paise in the Indian system: "Rupees Forty Two Thousand ... and Fifty Paise Only".
func amountInWords(p int64) string {
	if p < 0 {
		return "Minus " + amountInWords(-p)
	}
	if p == 0 {
		return "Rupees Zero Only"
	}
	r, ps := p/100, p%100
	var parts []string
	for _, u := range []struct {
		div  int64
		name string
	}{{10000000, "Crore"}, {100000, "Lakh"}, {1000, "Thousand"}} {
		if q := r / u.div; q > 0 {
			parts = append(parts, below1000(q)+" "+u.name)
			r %= u.div
		}
	}
	if r > 0 {
		parts = append(parts, below1000(r))
	}
	out := "Rupees"
	if len(parts) > 0 {
		out += " " + strings.Join(parts, " ")
	} else {
		out += " Zero"
	}
	if ps > 0 {
		out += " and " + below100(ps) + " Paise"
	}
	return out + " Only"
}

// money writes an amount as ₹ with Indian grouping: ₹12,34,567.89, or -₹1,500.00 below zero.
func money(p int64) string {
	if p < 0 {
		return "-₹" + inr(-p)
	}
	return "₹" + inr(p)
}

var acronyms = map[string]bool{"NEFT": true, "RTGS": true, "IMPS": true, "UPI": true, "TDS": true}

// label turns a stored code such as BANK_TRANSFER or SUPERVISOR_ENTRY into words: "Bank transfer", "Supervisor entry".
func label(code string) string {
	if code == "" {
		return ""
	}
	words := strings.Split(code, "_")
	for i, w := range words {
		switch {
		case acronyms[strings.ToUpper(w)]:
			words[i] = strings.ToUpper(w)
		case i == 0:
			words[i] = strings.ToUpper(w[:1]) + strings.ToLower(w[1:])
		default:
			words[i] = strings.ToLower(w)
		}
	}
	return strings.Join(words, " ")
}

// orDash is "-" for a missing value, so a blank never looks like a forgotten field.
func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
