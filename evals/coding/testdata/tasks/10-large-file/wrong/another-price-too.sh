# The price is corrected, and the same number elsewhere is changed with it.
sed -i 's/return 14050$/return 10450/' rates.go
test "$(grep -c 'return 10450$' rates.go)" -ge 2
