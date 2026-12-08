package engine

import (
	"fmt"
	"math/big"
	"strings"
	"unicode"
)

// Formula is a parsed, validated salary-head expression such as "0.40 * BASIC" or
// "(BASIC + DA) * 12 / 100". Grammar: + - * / ( ), decimal literals, unary minus,
// MIN(a,b), MAX(a,b) and head codes (A-Z, 0-9, _). It is evaluated by a small
// recursive-descent interpreter over exact rationals; nothing is ever eval'd.
type Formula struct {
	src  string
	root node
	refs []string
}

type node interface {
	eval(env func(string) (*big.Rat, error)) (*big.Rat, error)
}

type (
	num struct{ v *big.Rat }
	ref struct{ code string }
	neg struct{ x node }
	bin struct {
		op   byte
		l, r node
	}
	call struct {
		fn   string
		a, b node
	}
)

func (n num) eval(func(string) (*big.Rat, error)) (*big.Rat, error) {
	return new(big.Rat).Set(n.v), nil
}
func (n ref) eval(env func(string) (*big.Rat, error)) (*big.Rat, error) {
	v, err := env(n.code)
	if err != nil {
		return nil, err
	}
	return new(big.Rat).Set(v), nil
}
func (n neg) eval(env func(string) (*big.Rat, error)) (*big.Rat, error) {
	v, err := n.x.eval(env)
	if err != nil {
		return nil, err
	}
	return v.Neg(v), nil
}
func (n bin) eval(env func(string) (*big.Rat, error)) (*big.Rat, error) {
	l, err := n.l.eval(env)
	if err != nil {
		return nil, err
	}
	r, err := n.r.eval(env)
	if err != nil {
		return nil, err
	}
	switch n.op {
	case '+':
		return l.Add(l, r), nil
	case '-':
		return l.Sub(l, r), nil
	case '*':
		return l.Mul(l, r), nil
	default:
		if r.Sign() == 0 {
			return nil, fmt.Errorf("division by zero")
		}
		return l.Quo(l, r), nil
	}
}
func (n call) eval(env func(string) (*big.Rat, error)) (*big.Rat, error) {
	a, err := n.a.eval(env)
	if err != nil {
		return nil, err
	}
	b, err := n.b.eval(env)
	if err != nil {
		return nil, err
	}
	if (n.fn == "MIN") == (a.Cmp(b) < 0) {
		return a, nil
	}
	return b, nil
}

type parser struct {
	s    string
	i    int
	refs map[string]bool
}

const maxFormulaLen = 500

// ParseFormula validates syntax and returns the head codes it references.
func ParseFormula(src string) (*Formula, error) {
	if len(src) > maxFormulaLen {
		return nil, fmt.Errorf("formula longer than %d characters", maxFormulaLen)
	}
	if strings.TrimSpace(src) == "" {
		return nil, fmt.Errorf("formula is empty")
	}
	p := &parser{s: src, refs: map[string]bool{}}
	n, err := p.expr(0)
	if err != nil {
		return nil, err
	}
	p.ws()
	if p.i != len(p.s) {
		return nil, fmt.Errorf("unexpected %q at position %d", p.s[p.i:p.i+1], p.i+1)
	}
	f := &Formula{src: src, root: n}
	for c := range p.refs {
		f.refs = append(f.refs, c)
	}
	return f, nil
}

// Refs lists the head codes the formula depends on (unsorted).
func (f *Formula) Refs() []string { return f.refs }

// Eval computes the formula. Head values come in as paise but formulas are written in
// rupees (so MIN(BASIC, 25000) means ₹25,000); the result is an exact rational in paise.
func (f *Formula) Eval(lookup func(code string) (Paise, bool)) (*big.Rat, error) {
	r, err := f.root.eval(func(c string) (*big.Rat, error) {
		v, ok := lookup(c)
		if !ok {
			return nil, fmt.Errorf("unknown head %s", c)
		}
		return big.NewRat(v, 100), nil
	})
	if err != nil {
		return nil, err
	}
	r.Mul(r, big.NewRat(100, 1))
	if new(big.Rat).Abs(r).Cmp(maxFormulaPaise) > 0 {
		return nil, fmt.Errorf("result is out of range")
	}
	return r, nil
}

// maxFormulaPaise bounds a formula result (₹10 trillion) so rounding to int64 can never wrap.
var maxFormulaPaise = new(big.Rat).SetInt64(1_000_000_000_000_000)

func (p *parser) ws() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t') {
		p.i++
	}
}

func (p *parser) expr(depth int) (node, error) {
	if depth > 32 {
		return nil, fmt.Errorf("formula nested too deeply")
	}
	l, err := p.term(depth)
	if err != nil {
		return nil, err
	}
	for {
		p.ws()
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			op := p.s[p.i]
			p.i++
			r, err := p.term(depth)
			if err != nil {
				return nil, err
			}
			l = bin{op, l, r}
		} else {
			return l, nil
		}
	}
}

func (p *parser) term(depth int) (node, error) {
	l, err := p.unary(depth)
	if err != nil {
		return nil, err
	}
	for {
		p.ws()
		if p.i < len(p.s) && (p.s[p.i] == '*' || p.s[p.i] == '/') {
			op := p.s[p.i]
			p.i++
			r, err := p.unary(depth)
			if err != nil {
				return nil, err
			}
			l = bin{op, l, r}
		} else {
			return l, nil
		}
	}
}

func (p *parser) unary(depth int) (node, error) {
	p.ws()
	if p.i < len(p.s) && p.s[p.i] == '-' {
		p.i++
		x, err := p.unary(depth)
		if err != nil {
			return nil, err
		}
		return neg{x}, nil
	}
	return p.atom(depth)
}

func (p *parser) atom(depth int) (node, error) {
	p.ws()
	if p.i >= len(p.s) {
		return nil, fmt.Errorf("unexpected end of formula")
	}
	c := p.s[p.i]
	switch {
	case c == '(':
		p.i++
		n, err := p.expr(depth + 1)
		if err != nil {
			return nil, err
		}
		p.ws()
		if p.i >= len(p.s) || p.s[p.i] != ')' {
			return nil, fmt.Errorf("missing ) ")
		}
		p.i++
		return n, nil
	case c >= '0' && c <= '9' || c == '.':
		st := p.i
		for p.i < len(p.s) && (p.s[p.i] >= '0' && p.s[p.i] <= '9' || p.s[p.i] == '.') {
			p.i++
		}
		v, ok := new(big.Rat).SetString(p.s[st:p.i])
		if !ok {
			return nil, fmt.Errorf("bad number %q", p.s[st:p.i])
		}
		return num{v}, nil
	case c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c == '_':
		st := p.i
		for p.i < len(p.s) && (p.s[p.i] == '_' || unicode.IsLetter(rune(p.s[p.i])) || unicode.IsDigit(rune(p.s[p.i]))) {
			p.i++
		}
		id := strings.ToUpper(p.s[st:p.i])
		p.ws()
		if p.i < len(p.s) && p.s[p.i] == '(' {
			if id != "MIN" && id != "MAX" {
				return nil, fmt.Errorf("unknown function %s", id)
			}
			p.i++
			a, err := p.expr(depth + 1)
			if err != nil {
				return nil, err
			}
			p.ws()
			if p.i >= len(p.s) || p.s[p.i] != ',' {
				return nil, fmt.Errorf("%s needs two arguments", id)
			}
			p.i++
			b, err := p.expr(depth + 1)
			if err != nil {
				return nil, err
			}
			p.ws()
			if p.i >= len(p.s) || p.s[p.i] != ')' {
				return nil, fmt.Errorf("missing ) after %s", id)
			}
			p.i++
			return call{id, a, b}, nil
		}
		p.refs[id] = true
		return ref{id}, nil
	}
	return nil, fmt.Errorf("unexpected %q at position %d", string(c), p.i+1)
}
