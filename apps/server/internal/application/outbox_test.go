package application

import (
	"testing"
	"time"
)

func TestOutboxBackoffGrowsAndIsCapped(t *testing.T) {
	prev := time.Duration(0)
	for a := 1; a <= 6; a++ {
		d := OutboxBackoff(a)
		base := outboxBaseDelay << (a - 1)
		if d < base || d > base+base/5 {
			t.Fatalf("attempt %d: %v outside [%v, +20%%]", a, d, base)
		}
		if d <= prev {
			t.Fatalf("attempt %d did not grow: %v after %v", a, d, prev)
		}
		prev = d
	}
	if d := OutboxBackoff(50); d < outboxMaxDelay || d > outboxMaxDelay+outboxMaxDelay/5 {
		t.Fatalf("not capped: %v", d)
	}
}
