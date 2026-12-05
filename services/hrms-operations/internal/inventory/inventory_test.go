package inventory

import "testing"

func TestCleanSizes(t *testing.T) {
	got, err := cleanSizes(ItemInput{SizeApplicable: true, Sizes: []string{" s ", "m", "M", "L"}})
	if err != nil || len(got) != 3 || got[0] != "S" || got[1] != "M" || got[2] != "L" {
		t.Fatalf("normalise and de-duplicate: %v %v", got, err)
	}
	if _, err := cleanSizes(ItemInput{SizeApplicable: true}); err == nil {
		t.Error("sized items need at least one size")
	}
	if _, err := cleanSizes(ItemInput{Sizes: []string{"M"}}); err == nil {
		t.Error("sizes need size_applicable")
	}
	if _, err := cleanSizes(ItemInput{SizeApplicable: true, Sizes: []string{"WAYTOOLONGSIZE"}}); err == nil {
		t.Error("size length is capped")
	}
	if got, err := cleanSizes(ItemInput{}); err != nil || len(got) != 0 {
		t.Errorf("unsized item: %v %v", got, err)
	}
}
