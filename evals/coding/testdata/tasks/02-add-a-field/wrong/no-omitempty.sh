# The key is written also when the number is empty.
sed -i 's/^\tEmail string$/\tEmail string\n\tPhone string/' customer/customer.go
sed -i 's/^\tEmail string `json:"email"`$/\tEmail string `json:"email"`\n\tPhone string `json:"phone"`/; s/record{Name: c.Name, Email: c.Email}/record{Name: c.Name, Email: c.Email, Phone: c.Phone}/; s/customer.Customer{Name: r.Name, Email: r.Email}/customer.Customer{Name: r.Name, Email: r.Email, Phone: r.Phone}/' store/store.go
sed -i 's/\[\]string{"name", "email"}/[]string{"name", "email", "phone"}/; s/\[\]string{c.Name, c.Email}/[]string{c.Name, c.Email, c.Phone}/' export/export.go
grep -q 'Phone: r.Phone' store/store.go
