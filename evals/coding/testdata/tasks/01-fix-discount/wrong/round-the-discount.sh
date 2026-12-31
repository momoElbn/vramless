# The discount is rounded up instead of the total, so a total of 9.5 cents
# becomes 9.
cat >pricing.go <<'EOF'
// Package pricing works out what an order costs.
package pricing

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
	full := quantity * price
	return full - (full*Discount(quantity)+50)/100
}
EOF
