package pricing

import "testing"

func TestTotal(t *testing.T) {
	if got := Total(3, 500); got != 1500 {
		t.Errorf("Total(3, 500) = %d, want 1500", got)
	}
	if got := Total(20, 199); got != 3781 {
		t.Errorf("Total(20, 199) = %d, want 3781", got)
	}
	if got := Total(10, 3); got != 29 { // 28.5 cents, rounded up
		t.Errorf("Total(10, 3) = %d, want 29", got)
	}
}

func TestDiscount(t *testing.T) {
	if got := Discount(10); got != 5 {
		t.Errorf("Discount(10) = %d, want 5", got)
	}
}
