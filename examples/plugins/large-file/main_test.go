package main

import (
	"github.com/ivanyugueros/Numantia/sdk"
	"testing"
)

func TestEvaluate(t *testing.T) {
	run := evaluate(10)
	for _, tc := range []struct {
		add, del int
		want     string
	}{{5, 5, "pass"}, {6, 5, "flag"}} {
		got := run(sdk.Request{Files: []sdk.File{{Additions: tc.add, Deletions: tc.del}}})
		if got.Verdict != tc.want {
			t.Fatal(got)
		}
	}
}
