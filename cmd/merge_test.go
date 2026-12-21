package cmd

import (
	"slices"
	"testing"
)

func TestMergeTakesOneFileAfterDash(t *testing.T) {
	for _, test := range []struct {
		args  []string
		paths []string
	}{
		{[]string{"merge"}, nil},
		{[]string{"merge", "--", "subdir/--conflict"}, []string{"subdir/--conflict"}},
		{[]string{"merge", "--", "a b.go"}, []string{"a b.go"}},
	} {
		code, _, got, err := execTest(t, test.args...)
		if code != 0 || err != nil || got == nil || !slices.Equal(got.Paths, test.paths) {
			t.Errorf("%q: code %d, error %v, got %v", test.args, code, err, got)
		}
	}
}
