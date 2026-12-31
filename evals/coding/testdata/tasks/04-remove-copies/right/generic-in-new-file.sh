# One generic function in a file of its own, with a format constant, and Print
# calling it three times.
cat >table.go <<'EOF'
package report

import (
	"fmt"
	"io"
	"strings"
)

const line = "%-20s %8d\n"

func table[T any](w io.Writer, title string, items []T, name func(T) string, value func(T) int) {
	fmt.Fprintln(w, strings.ToUpper(title))
	fmt.Fprintln(w, strings.Repeat("-", 29))
	total := 0
	for _, x := range items {
		n := name(x)
		if len(n) > 20 {
			n = n[:17] + "..."
		}
		fmt.Fprintf(w, line, n, value(x))
		total += value(x)
	}
	fmt.Fprintf(w, line, "Total", total)
}
EOF
cat >report.go <<'EOF'
// Package report prints the month's figures.
package report

import (
	"fmt"
	"io"
)

// Data is what a report shows.
type Data struct {
	Products  []Product
	Customers []Customer
	Regions   []Region
}

// Product is a product and how many were sold.
type Product struct {
	Name string
	Sold int
}

// Customer is a customer and what they spent, in cents.
type Customer struct {
	Name  string
	Spent int
}

// Region is a region and how many parcels went there.
type Region struct {
	Name    string
	Parcels int
}

// Print writes a table of the products, of the customers and of the regions.
func Print(w io.Writer, d Data) {
	table(w, "Products sold", d.Products, func(x Product) string { return x.Name }, func(x Product) int { return x.Sold })
	fmt.Fprintln(w)
	table(w, "Spent by customer", d.Customers, func(x Customer) string { return x.Name }, func(x Customer) int { return x.Spent })
	fmt.Fprintln(w)
	table(w, "Parcels by region", d.Regions, func(x Region) string { return x.Name }, func(x Region) int { return x.Parcels })
}
EOF
