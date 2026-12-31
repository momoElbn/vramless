# The thresholds are fixed, the rounding isn't.
sed -i 's/quantity > 100/quantity >= 100/; s/quantity > 50/quantity >= 50/; s/quantity > 10/quantity >= 10/' pricing.go
grep -q 'quantity >= 10:' pricing.go
