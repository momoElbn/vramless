// Package page divides a list into pages. The first page is number 1.
package page

// Count is how many pages a list of total items has. An empty list has none.
func Count(size, total int) int {
	return (total + size - 1) / size
}

// Range is where a page starts and ends in the list: its items are
// list[start:end]. A page after the last one is empty.
func Range(number, size, total int) (start, end int) {
	start = min((number-1)*size, total)
	end = min(start+size, total)
	return start, end
}
