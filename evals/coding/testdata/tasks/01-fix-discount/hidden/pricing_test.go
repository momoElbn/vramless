package pricing

import "testing"

func TestTotal(t *testing.T) {
	for _, tc := range []struct{ quantity, price, want int }{
		{3, 500, 1500}, {20, 199, 3781}, {0, 500, 0},
		{10, 1, 10}, {10, 3, 29}, {11, 7, 73}, // 9.5, 28.5 and 73.15 cents
		{9, 100, 900}, {10, 100, 950}, {49, 100, 4655}, {50, 100, 4400}, {99, 100, 8712}, {100, 100, 8000},
	} {
		if got := Total(tc.quantity, tc.price); got != tc.want {
			t.Errorf("Total(%d, %d) = %d, want %d", tc.quantity, tc.price, got, tc.want)
		}
	}
}

func TestDiscount(t *testing.T) {
	for quantity, want := range map[int]int{0: 0, 9: 0, 10: 5, 49: 5, 50: 12, 99: 12, 100: 20, 5000: 20} {
		if got := Discount(quantity); got != want {
			t.Errorf("Discount(%d) = %d, want %d", quantity, got, want)
		}
	}
}
