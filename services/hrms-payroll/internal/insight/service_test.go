package insight

import "testing"

func TestLikeArgEscapesWildcards(t *testing.T) {
	cases := map[string]string{"ravi": "%ravi%", "100%": `%100\%%`, "a_b": `%a\_b%`, "back" + `\` + "slash": "%back" + `\\` + "slash%"}
	for in, want := range cases {
		if got := likeArg(in); got != want {
			t.Fatalf("%q: got %q want %q", in, got, want)
		}
	}
}
