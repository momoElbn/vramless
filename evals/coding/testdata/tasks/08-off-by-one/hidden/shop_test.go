package shop

import (
	"fmt"
	"slices"
	"testing"

	"example.com/shop/catalog"
	"example.com/shop/page"
)

func TestEveryProductIsListedOnce(t *testing.T) {
	for _, total := range []int{0, 1, 9, 10, 11, 19, 20, 21, 100} {
		var c catalog.Catalog
		for i := range total {
			c = append(c, fmt.Sprint("product ", i))
		}
		var seen []string
		pages := 0
		for number := 1; ; number++ {
			products, more := c.List(number)
			if len(products) == 0 && number > 1 {
				t.Errorf("%d products: page %d is empty, and page %d said it was there", total, number, number-1)
			}
			seen = append(seen, products...)
			pages = number
			if !more || number > 50 {
				break
			}
		}
		if !slices.Equal(seen, []string(c)) {
			t.Errorf("%d products: the pages have %d: %q", total, len(seen), seen)
		}
		if want := max(1, (total+9)/10); pages != want {
			t.Errorf("%d products: %d pages, want %d", total, pages, want)
		}
		if products, more := c.List(pages + 1); len(products) != 0 || more {
			t.Errorf("%d products: the page after the last has %q, more: %v", total, products, more)
		}
	}
	if products, more := (catalog.Catalog{"a"}).List(0); len(products) != 0 || more {
		t.Errorf("page 0 has %q, more: %v", products, more)
	}
}

func TestPage(t *testing.T) {
	for total, want := range map[int]int{0: 0, 1: 1, 3: 1, 4: 2, 6: 2, 7: 3} {
		if got := page.Count(3, total); got != want {
			t.Errorf("Count(3, %d) = %d, want %d", total, got, want)
		}
	}
	for number, want := range map[int][2]int{1: {0, 3}, 2: {3, 6}, 3: {6, 7}, 4: {7, 7}} {
		if start, end := page.Range(number, 3, 7); start != want[0] || end != want[1] {
			t.Errorf("Range(%d, 3, 7) = %d, %d; want %v", number, start, end, want)
		}
	}
}
