// Package catalog lists the shop's products.
package catalog

import "example.com/shop/page"

// PerPage is how many products a page shows.
const PerPage = 10

// Catalog is the products, in the order they are shown.
type Catalog []string

// List returns the products of a page, and whether another page comes after it.
func (c Catalog) List(number int) (products []string, more bool) {
	if number < 1 {
		return nil, false
	}
	start, end := page.Range(number, PerPage, len(c))
	return c[start:end], number <= page.Count(PerPage, len(c))
}
