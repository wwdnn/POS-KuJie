package model

import (
	"strings"
	"testing"
)

// lama: TestCustomerLabelRejectsControlChars
func TestCustomerLabelRejectsControlChars(t *testing.T) {
	for name, in := range map[string]string{"esc": "Bu\x1bdi", "newline": "Bu\ndi", "cr": "Bu\rdi", "tab": "Bu\tdi", "nbsp only": "\u00a0\u00a0", "61": strings.Repeat("x", 61)} {
		if _, err := CustomerLabel(&in, false); err != ErrInvalidCustomerLabel {
			t.Errorf("%s: err = %v", name, err)
		}
	}

	for _, in := range []string{strings.Repeat("🙂", 60), "\u00a0Budi\u00a0"} {
		if _, err := CustomerLabel(&in, false); err != nil {
			t.Errorf("%q: %v", in, err)
		}
	}
}
