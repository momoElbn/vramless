package service

import (
	"bufio"
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// FormatEnv writes env as the file `vramless serve --env-file` reads: one
// KEY=VALUE per line. A Windows Scheduled Task has no environment of its own,
// so the gateway reads its settings from this file at start. It holds nothing
// secret, as Spec.Env promises.
func FormatEnv(env map[string]string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString("# Written by `vramless up`; `vramless down` removes it.\n")
	for _, k := range slices.Sorted(maps.Keys(env)) {
		if k == "" || strings.ContainsAny(k, "=\r\n\x00") || strings.ContainsAny(env[k], "\r\n\x00") {
			return nil, fmt.Errorf("service: %q can't be written to an environment file", k)
		}
		fmt.Fprintf(&b, "%s=%s\n", k, env[k])
	}
	return b.Bytes(), nil
}

// ParseEnv reads what FormatEnv wrote. Blank lines and lines starting with #
// are skipped.
func ParseEnv(data []byte) (map[string]string, error) {
	env := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimRight(sc.Text(), "\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || k == "" {
			return nil, fmt.Errorf("line %d: want KEY=VALUE", n)
		}
		env[k] = v
	}
	return env, sc.Err()
}
