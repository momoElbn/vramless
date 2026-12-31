// Package store keeps the customers in a JSON file.
package store

import (
	"encoding/json"
	"os"

	"example.com/crm/customer"
)

// record is a customer as the file has it.
type record struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone,omitempty"`
}

// Save writes the customers to path.
func Save(path string, customers []customer.Customer) error {
	records := make([]record, len(customers))
	for i, c := range customers {
		records[i] = record{Name: c.Name, Email: c.Email, Phone: c.Phone}
	}
	data, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// Load reads the customers from path.
func Load(path string) ([]customer.Customer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var records []record
	if err := json.Unmarshal(data, &records); err != nil {
		return nil, err
	}
	customers := make([]customer.Customer, len(records))
	for i, r := range records {
		customers[i] = customer.Customer{Name: r.Name, Email: r.Email, Phone: r.Phone}
	}
	return customers, nil
}
