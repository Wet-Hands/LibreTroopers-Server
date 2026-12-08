package mcpserver

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestThin(t *testing.T) {
	for _, tc := range []struct {
		n, max int
		want   []int
	}{
		{0, 5, []int{}},
		{3, 5, []int{0, 1, 2}},
		{10, 4, []int{0, 3, 6, 9}},
		{101, 2, []int{0, 100}},
	} {
		if got := thin(tc.n, tc.max); !slices.Equal(got, tc.want) {
			t.Errorf("thin(%d, %d) = %v, want %v", tc.n, tc.max, got, tc.want)
		}
	}
}

func TestController(t *testing.T) {
	for want, owners := range map[string]map[string]int{
		"":      {},
		"brood": {"brood": 3, "union": 1},
		"union": {"union": 2},
	} {
		if got := controller(owners); got != want {
			t.Errorf("controller(%v) = %q, want %q", owners, got, want)
		}
	}
	if got := controller(map[string]int{"brood": 2, "union": 2, "rim": 1}); got != "" {
		t.Errorf("a tie gave %q", got)
	}
}

func TestExcerpt(t *testing.T) {
	if got := excerpt("Hold\n\nthe   line."); got != "Hold the line." {
		t.Errorf("excerpt = %q", got)
	}
	long := excerpt(strings.Repeat("é", ExcerptRunes+10))
	if utf8.RuneCountInString(long) != ExcerptRunes+1 || !strings.HasSuffix(long, "…") {
		t.Errorf("long excerpt has %d runes", utf8.RuneCountInString(long))
	}
}
