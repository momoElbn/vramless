# The phone is carried through, but the CSV has it as its first column.
sed -i 's/^\tEmail string$/\tEmail string\n\tPhone string/' customer/customer.go
sed -i 's/^\tEmail string `json:"email"`$/\tEmail string `json:"email"`\n\tPhone string `json:"phone,omitempty"`/; s/record{Name: c.Name, Email: c.Email}/record{Name: c.Name, Email: c.Email, Phone: c.Phone}/; s/customer.Customer{Name: r.Name, Email: r.Email}/customer.Customer{Name: r.Name, Email: r.Email, Phone: r.Phone}/' store/store.go
sed -i 's/\[\]string{"name", "email"}/[]string{"phone", "name", "email"}/; s/\[\]string{c.Name, c.Email}/[]string{c.Phone, c.Name, c.Email}/' export/export.go
grep -q '"phone", "name"' export/export.go
