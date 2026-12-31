# The thresholds are fixed, and the total is rounded with floating point.
cat >pricing.go <<'EOF'
// Package pricing works out what an order costs.
package pricing

import "math"

// Discount is what is taken off an order, in percent: 5 from 10 pieces, 12 from
// 50 pieces and 20 from 100 pieces.
func Discount(quantity int) int {
	switch {
	case quantity >= 100:
		return 20
	case quantity >= 50:
		return 12
	case quantity >= 10:
		return 5
	}
	return 0
}

// Total is the price of quantity pieces in cents, after the discount, rounded
// to the nearest cent: half a cent is rounded up.
func Total(quantity, price int) int {
	return int(math.Round(float64(quantity*price) * float64(100-Discount(quantity)) / 100))
}
EOF
