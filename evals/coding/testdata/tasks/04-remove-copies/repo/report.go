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
	fmt.Fprintln(w, strings.ToUpper("Products sold"))
	fmt.Fprintln(w, strings.Repeat("-", 29))
	productTotal := 0
	for _, x := range d.Products {
		name := x.Name
		if len(name) > 20 {
			name = name[:17] + "..."
		}
		fmt.Fprintf(w, "%-20s %8d\n", name, x.Sold)
		productTotal += x.Sold
	}
	fmt.Fprintf(w, "%-20s %8d\n", "Total", productTotal)

	fmt.Fprintln(w)
	fmt.Fprintln(w, strings.ToUpper("Spent by customer"))
	fmt.Fprintln(w, strings.Repeat("-", 29))
	customerTotal := 0
	for _, x := range d.Customers {
		name := x.Name
		if len(name) > 20 {
			name = name[:17] + "..."
		}
		fmt.Fprintf(w, "%-20s %8d\n", name, x.Spent)
		customerTotal += x.Spent
	}
	fmt.Fprintf(w, "%-20s %8d\n", "Total", customerTotal)

	fmt.Fprintln(w)
	fmt.Fprintln(w, strings.ToUpper("Parcels by region"))
	fmt.Fprintln(w, strings.Repeat("-", 29))
	regionTotal := 0
	for _, x := range d.Regions {
		name := x.Name
		if len(name) > 20 {
			name = name[:17] + "..."
		}
		fmt.Fprintf(w, "%-20s %8d\n", name, x.Parcels)
		regionTotal += x.Parcels
	}
	fmt.Fprintf(w, "%-20s %8d\n", "Total", regionTotal)
}
