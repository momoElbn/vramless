# A value under 1 is refused with exit code 1.
cat >main.go <<'EOF'
// Command wordcount counts the words of its input and prints the most frequent
// ones.
package main

import (
	"bufio"
	"cmp"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

func main() {
	top := flag.Int("top", 10, "how many words to print")
	shortest := flag.Int("min", 1, "leave out words with fewer letters")
	flag.Parse()
	if *top < 1 {
		fmt.Fprintln(os.Stderr, "wordcount: -top must be 1 or more")
		os.Exit(2)
	}
	if *shortest < 1 {
		fmt.Fprintln(os.Stderr, "wordcount: -min must be 1 or more")
		os.Exit(1)
	}

	counts := map[string]int{}
	in := bufio.NewScanner(os.Stdin)
	in.Split(bufio.ScanWords)
	for in.Scan() {
		word := strings.ToLower(strings.Trim(in.Text(), ".,;:!?\"'()"))
		if word != "" && utf8.RuneCountInString(word) >= *shortest {
			counts[word]++
		}
	}
	if err := in.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "wordcount:", err)
		os.Exit(1)
	}

	var words []string
	for w := range counts {
		words = append(words, w)
	}
	slices.SortFunc(words, func(a, b string) int {
		return cmp.Or(counts[b]-counts[a], strings.Compare(a, b))
	})
	for _, w := range words[:min(*top, len(words))] {
		fmt.Printf("%d %s\n", counts[w], w)
	}
}
EOF
