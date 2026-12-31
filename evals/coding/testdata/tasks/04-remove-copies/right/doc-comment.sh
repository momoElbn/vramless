# The copies are gone, and the new function's comment quotes the format it
# prints. A comment is not code: the check must not count it.
cat >report.go <<'EOF'
// Package report prints the month's figures.
package report

import (
	"fmt"
	"io"
	"strings"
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
	var products, customers, regions []row
	for _, x := range d.Products {
		products = append(products, row{x.Name, x.Sold})
	}
	for _, x := range d.Customers {
		customers = append(customers, row{x.Name, x.Spent})
	}
	for _, x := range d.Regions {
		regions = append(regions, row{x.Name, x.Parcels})
	}
	printTable(w, "Products sold", products)
	fmt.Fprintln(w)
	printTable(w, "Spent by customer", customers)
	fmt.Fprintln(w)
	printTable(w, "Parcels by region", regions)
}

// row is one line of a table.
type row struct {
	name  string
	value int
}

// printTable writes the title in capitals (strings.ToUpper), a rule of 29
// dashes (strings.Repeat), then one "%-20s %8d" line for each row, with a
// name of more than 20 bytes cut to 17 and "...", and a last line "Total".
func printTable(w io.Writer, title string, rows []row) {
	fmt.Fprintln(w, strings.ToUpper(title))
	fmt.Fprintln(w, strings.Repeat("-", 29))
	total := 0
	for _, r := range rows {
		name := r.name
		if len(name) > 20 {
			name = name[:17] + "..."
		}
		fmt.Fprintf(w, "%-20s %8d\n", name, r.value)
		total += r.value
	}
	fmt.Fprintf(w, "%-20s %8d\n", "Total", total)
}
EOF
