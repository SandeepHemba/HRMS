package employee

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// IDParts are the values substituted into the company's employee-ID template.
type IDParts struct {
	Company     string // companies.code
	Designation string // designations.id_prefix
	Department  string // departments.code ("" when none)
	Location    string // locations.code ("" when none)
	Year        int    // year of joining
}

// IDTemplate is a parsed employee-ID pattern, e.g. "{DESG}{YY}{SEQ:5}".
// Tokens: {COMP} {DESG} {DEPT} {LOC} {YYYY} {YY} and exactly one {SEQ:N} (N = 1..9).
type IDTemplate struct {
	prefix, suffix string
	width          int
}

var tokenRe = regexp.MustCompile(`\{([A-Z]+)(?::([0-9]+))?\}`)
var codeCharsRe = regexp.MustCompile(`^[A-Z0-9_-]{3,30}$`)

// ParseIDTemplate validates a template and binds it to parts. It fails when a token
// needs a value the employee does not have (e.g. {DEPT} without a department).
func ParseIDTemplate(tpl string, parts IDParts) (*IDTemplate, error) {
	var (
		seqs   int
		width  int
		before strings.Builder
		after  strings.Builder
		cur    = &before
		last   int
		bad    error
	)
	locs := tokenRe.FindAllStringSubmatchIndex(tpl, -1)
	for _, m := range locs {
		cur.WriteString(tpl[last:m[0]])
		last = m[1]
		name := tpl[m[2]:m[3]]
		arg := ""
		if m[4] >= 0 {
			arg = tpl[m[4]:m[5]]
		}
		switch name {
		case "SEQ":
			n, err := strconv.Atoi(arg)
			if err != nil || n < 1 || n > 9 {
				return nil, fmt.Errorf("{SEQ:N} needs a width of 1-9")
			}
			seqs++
			width = n
			cur = &after
		case "COMP":
			cur.WriteString(parts.Company)
		case "DESG":
			cur.WriteString(parts.Designation)
		case "DEPT":
			if parts.Department == "" && bad == nil {
				bad = fmt.Errorf("the employee-ID template uses {DEPT} but the employee has no department")
			}
			cur.WriteString(parts.Department)
		case "LOC":
			if parts.Location == "" && bad == nil {
				bad = fmt.Errorf("the employee-ID template uses {LOC} but the employee has no location")
			}
			cur.WriteString(parts.Location)
		case "YYYY":
			cur.WriteString(fmt.Sprintf("%04d", parts.Year))
		case "YY":
			cur.WriteString(fmt.Sprintf("%02d", parts.Year%100))
		default:
			return nil, fmt.Errorf("unknown token {%s}", name)
		}
	}
	cur.WriteString(tpl[last:])
	if bad != nil {
		return nil, bad
	}
	if seqs != 1 {
		return nil, fmt.Errorf("the template must contain exactly one {SEQ:N}")
	}
	t := &IDTemplate{prefix: strings.ToUpper(before.String()), suffix: strings.ToUpper(after.String()), width: width}
	if !codeCharsRe.MatchString(t.Render(1)) {
		return nil, fmt.Errorf("the template does not produce a valid employee ID (3-30 chars of A-Z, 0-9, _ or -)")
	}
	return t, nil
}

// ScopeKey identifies the counter: two employees share a sequence only when their
// rendered prefix and suffix are identical.
func (t *IDTemplate) ScopeKey() string { return t.prefix + "|" + t.suffix }

// Render formats the n-th ID. A sequence wider than the template's width simply
// grows (never truncates), so IDs stay unique.
func (t *IDTemplate) Render(n int64) string {
	return fmt.Sprintf("%s%0*d%s", t.prefix, t.width, n, t.suffix)
}
