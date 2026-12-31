# Count with a remainder test, Range fixed, and List asks whether the page
# ends before the list does.
cat >page/page.go <<'EOF'
// Package page divides a list into pages. The first page is number 1.
package page

// Count is how many pages a list of total items has. An empty list has none.
func Count(size, total int) int {
	n := total / size
	if total%size != 0 {
		n++
	}
	return n
}

// Range is where a page starts and ends in the list: its items are
// list[start:end]. A page after the last one is empty.
func Range(number, size, total int) (start, end int) {
	start = min((number-1)*size, total)
	end = min(start+size, total)
	return start, end
}
EOF
sed -i 's/return c\[start:end\], number <= page.Count(PerPage, len(c))/return c[start:end], end < len(c)/' catalog/catalog.go
grep -q 'end < len(c)' catalog/catalog.go
