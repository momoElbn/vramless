# The JSON tags move onto customer.Customer, with Phone first, and store
# writes the type itself.
cat >customer/customer.go <<'EOF'
// Package customer has the shop's customers.
package customer

// Customer is one customer.
type Customer struct {
	Phone string `json:"phone,omitempty"`
	Name  string `json:"name"`
	Email string `json:"email"`
}
EOF
cat >store/store.go <<'EOF'
// Package store keeps the customers in a JSON file.
package store

import (
	"encoding/json"
	"os"

	"example.com/crm/customer"
)

// Save writes the customers to path.
func Save(path string, customers []customer.Customer) error {
	data, err := json.MarshalIndent(customers, "", "  ")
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
	var customers []customer.Customer
	if err := json.Unmarshal(data, &customers); err != nil {
		return nil, err
	}
	return customers, nil
}
EOF
sed -i 's/\[\]string{"name", "email"}/[]string{"name", "email", "phone"}/; s/\[\]string{c.Name, c.Email}/[]string{c.Name, c.Email, c.Phone}/' export/export.go
