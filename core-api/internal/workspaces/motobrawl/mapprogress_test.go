package motobrawl

import "testing"

func TestIntPtrToJSON(t *testing.T) {
	if got := intPtrToJSON(nil); got != nil {
		t.Errorf("intPtrToJSON(nil) = %v, want nil", got)
	}
	v := 42
	if got := intPtrToJSON(&v); got != 42 {
		t.Errorf("intPtrToJSON(&42) = %v, want 42", got)
	}
}

func TestStarsForRank(t *testing.T) {
	cases := []struct{ rank, want int }{
		{1, 3}, {2, 2}, {3, 2}, {4, 1}, {10, 1},
	}
	for _, c := range cases {
		if got := starsForRank(c.rank); got != c.want {
			t.Errorf("starsForRank(%d) = %d, want %d", c.rank, got, c.want)
		}
	}
}
