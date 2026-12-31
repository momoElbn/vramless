# The price of the band below is changed instead: up to 10 kg.
perl -0pi -e 's/(func NorwayExpress\(grams int\) int \{.*?grams <= 10000:\n\t\treturn )8900/${1}10450/s' rates.go
grep -q 'return 10450' rates.go
