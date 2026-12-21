package diagnostics

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestCodes(t *testing.T) {
	cause := errors.New("/private/SECRET")
	for code, status := range map[Code]int{Usage: 2, Invalid: 2, Permission: 1, Storage: 1, Internal: 1} {
		e := fmt.Errorf("wrapped: %w", New(code, cause))
		if got, n := Classify(e); got != code || n != status || !errors.Is(e, cause) || strings.Contains(e.Error(), "SECRET") {
			t.Fatal(e)
		}
	}
	if c, n := Classify(cause); c != Internal || n != 1 {
		t.Fatal(c, n)
	}
	if _, n := Classify(nil); n != 0 {
		t.Fatal(n)
	}
}
