# The price is corrected, and NorwayExpress is rewritten as a table, which
# gives the same prices.
perl -0pi -e 's/func NorwayExpress\(grams int\) int \{.*?\n\}\n/func NorwayExpress(grams int) int {\n\tfor _, band := range []struct{ upTo, cents int }{{500, 1450}, {1000, 2250}, {2000, 3800}, {5000, 7200}, {10000, 8900}, {20000, 10450}} {\n\t\tif grams <= band.upTo {\n\t\t\treturn band.cents\n\t\t}\n\t}\n\treturn 16300\n}\n/s' rates.go
grep -q '{20000, 10450}' rates.go
