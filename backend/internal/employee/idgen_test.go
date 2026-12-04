package employee

import "testing"

func TestIDTemplate(t *testing.T) {
	parts := IDParts{Company: "ACME482", Designation: "ENG", Department: "OPS", Location: "PUN", Year: 2026}
	cases := []struct {
		tpl, want, scope string
		n                int64
	}{
		{"{DESG}{YY}{SEQ:5}", "ENG2600001", "ENG26|", 1},
		{"{DESG}{YY}{SEQ:5}", "ENG2600042", "ENG26|", 42},
		{"{COMP}-{YYYY}-{SEQ:4}", "ACME482-2026-0007", "ACME482-2026-|", 7},
		{"{LOC}{DEPT}{SEQ:3}X", "PUNOPS012X", "PUNOPS|X", 12},
		{"{DESG}{SEQ:2}", "ENG100", "ENG|", 100}, // never truncates
	}
	for _, c := range cases {
		tp, err := ParseIDTemplate(c.tpl, parts)
		if err != nil {
			t.Fatalf("%s: %v", c.tpl, err)
		}
		if got := tp.Render(c.n); got != c.want {
			t.Errorf("%s n=%d: got %s want %s", c.tpl, c.n, got, c.want)
		}
		if tp.ScopeKey() != c.scope {
			t.Errorf("%s scope: got %q want %q", c.tpl, tp.ScopeKey(), c.scope)
		}
	}
	for _, bad := range []string{"{DESG}", "{SEQ:5}{SEQ:3}", "{FOO}{SEQ:3}", "{SEQ:0}", "{SEQ}", "{SEQ:12}", "a b{SEQ:3}", ""} {
		if _, err := ParseIDTemplate(bad, parts); err == nil {
			t.Errorf("template %q should be rejected", bad)
		}
	}
	if _, err := ParseIDTemplate("{DEPT}{SEQ:3}", IDParts{Designation: "ENG", Year: 2026}); err == nil {
		t.Error("{DEPT} without a department must be rejected")
	}
}
