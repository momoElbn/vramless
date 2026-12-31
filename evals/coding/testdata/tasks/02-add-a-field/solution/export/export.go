// Package export writes the customers for a spreadsheet.
package export

import (
	"encoding/csv"
	"io"

	"example.com/crm/customer"
)

// CSV writes a header and one line for each customer.
func CSV(w io.Writer, customers []customer.Customer) error {
	out := csv.NewWriter(w)
	if err := out.Write([]string{"name", "email", "phone"}); err != nil {
		return err
	}
	for _, c := range customers {
		if err := out.Write([]string{c.Name, c.Email, c.Phone}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}
