# The flag's default is 0, meaning "not given"; a value given is checked with
# flag.Visit. Letters are counted with unicode.IsLetter.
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
	"unicode"
)

func letters(w string) int {
	n := 0
	for _, r := range w {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

func main() {
	top := flag.Int("top", 10, "how many words to print")
	minLetters := flag.Int("min", 0, "leave out the words with fewer letters")
	flag.Parse()
	if *top < 1 {
		fmt.Fprintln(os.Stderr, "wordcount: -top must be 1 or more")
		os.Exit(2)
	}
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "min" && *minLetters < 1 {
			fmt.Fprintln(os.Stderr, "wordcount: -min must be 1 or more")
			os.Exit(2)
		}
	})

	counts := map[string]int{}
	in := bufio.NewScanner(os.Stdin)
	in.Split(bufio.ScanWords)
	for in.Scan() {
		word := strings.ToLower(strings.Trim(in.Text(), ".,;:!?\"'()"))
		if word != "" && letters(word) >= *minLetters {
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
