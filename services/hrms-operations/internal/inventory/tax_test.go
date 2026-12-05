package inventory

import "testing"

func TestSplitTax(t *testing.T) {
	cases := []struct {
		name          string
		taxable       int64
		bps           int
		intra         bool
		cgst, sgst, i int64
	}{
		{"odd paisa goes to SGST", 33333, 500, true, 833, 834, 0}, // 16.6665 -> 16.67
		{"even split", 100000, 1800, true, 9000, 9000, 0},
		{"inter-state is IGST only", 400000, 500, false, 0, 0, 20000},
		{"half-up rounding", 10, 500, false, 0, 0, 1}, // 0.5 paise -> 1
		{"below half rounds down", 9, 500, false, 0, 0, 0},
		{"exempt", 123456, 0, true, 0, 0, 0},
	}
	for _, c := range cases {
		cg, sg, ig := splitTax(c.taxable, c.bps, c.intra)
		if cg != c.cgst || sg != c.sgst || ig != c.i {
			t.Errorf("%s: got %d/%d/%d want %d/%d/%d", c.name, cg, sg, ig, c.cgst, c.sgst, c.i)
		}
		if c.intra && cg+sg != (c.taxable*int64(c.bps)+5000)/10000 {
			t.Errorf("%s: halves must sum to the tax", c.name)
		}
	}
}
