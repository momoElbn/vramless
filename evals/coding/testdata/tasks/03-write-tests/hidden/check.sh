# The model's tests have to pass on the code as it is, and to fail on each copy
# with a mistake in it.
set -eu
ls ./*_test.go >/dev/null
go vet ./...
go test -count=1 ./...
for m in mutants/*.txt; do
	cp "$m" version.go
	go build ./...
	if go test -count=1 ./... >/dev/null 2>&1; then
		echo "the tests don't notice the mistake in $m"
		exit 1
	fi
done
