# Range and List are fixed, but Count still says 1 page for an empty list.
sed -i 's/end = min(start+size-1, total)/end = min(start+size, total)/' page/page.go
sed -i 's/return c\[start:end\], number <= page.Count(PerPage, len(c))/return c[start:end], end < len(c)/' catalog/catalog.go
grep -q 'end < len(c)' catalog/catalog.go
