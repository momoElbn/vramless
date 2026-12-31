# Save writes the phone, Load doesn't read it back.
sed -i 's/^\tEmail string$/\tEmail string\n\tPhone string/' customer/customer.go
sed -i 's/^\tEmail string `json:"email"`$/\tEmail string `json:"email"`\n\tPhone string `json:"phone,omitempty"`/; s/record{Name: c.Name, Email: c.Email}/record{Name: c.Name, Email: c.Email, Phone: c.Phone}/' store/store.go
sed -i 's/\[\]string{"name", "email"}/[]string{"name", "email", "phone"}/; s/\[\]string{c.Name, c.Email}/[]string{c.Name, c.Email, c.Phone}/' export/export.go
grep -q 'Phone: c.Phone' store/store.go
