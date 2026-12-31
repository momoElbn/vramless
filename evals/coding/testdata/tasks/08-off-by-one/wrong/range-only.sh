# Only Range is fixed: every product is listed, but the last page still says
# that another page comes.
sed -i 's/end = min(start+size-1, total)/end = min(start+size, total)/' page/page.go
grep -q 'start+size, total' page/page.go
