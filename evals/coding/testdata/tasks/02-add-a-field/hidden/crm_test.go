package crm

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"example.com/crm/customer"
	"example.com/crm/export"
	"example.com/crm/store"
)

var customers = []customer.Customer{
	{Name: "Ana", Email: "ana@example.com", Phone: "+1 514 555 0101"},
	{Name: "Bo", Email: "bo@example.com"},
}

func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "customers.json")
	if err := store.Save(path, customers); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load(path)
	if err != nil || !slices.Equal(got, customers) {
		t.Errorf("Load = %+v, %v; want %+v", got, err, customers)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), `"phone"`); n != 1 {
		t.Errorf("the file has phone %d times, want once: a customer without one has no key\n%s", n, data)
	}
}

func TestStoreReadsAnOldFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "customers.json")
	if err := os.WriteFile(path, []byte(`[{"name": "Bo", "email": "bo@example.com"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := store.Load(path)
	if err != nil || !slices.Equal(got, customers[1:]) {
		t.Errorf("Load = %+v, %v", got, err)
	}
}

func TestCSV(t *testing.T) {
	var out strings.Builder
	if err := export.CSV(&out, customers); err != nil {
		t.Fatal(err)
	}
	want := "name,email,phone\nAna,ana@example.com,+1 514 555 0101\nBo,bo@example.com,\n"
	if out.String() != want {
		t.Errorf("CSV =\n%swant\n%s", &out, want)
	}
}
