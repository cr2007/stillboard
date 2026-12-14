//go:build ignore

// Command gen_arabic writes arabic.go from Unicode ArabicShaping.txt and UnicodeData.txt.
// Download the two files of Unicode 18.0.0 (the URLs are in arabic.go) into a new folder <dir>, then run in board/:
//
//	go run gen_arabic.go <dir>/ArabicShaping.txt <dir>/UnicodeData.txt arabic.go
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"go/format"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"
)

// version is the Unicode version of the input files.
const version = "18.0.0"

// lines calls f with the trimmed fields of each data line of the UCD file at path. It drops comments and empty lines.
func lines(path string, f func(fields []string)) {
	file, err := os.Open(path)
	if err != nil {
		log.Fatal(err)
	}
	defer file.Close()
	sc := bufio.NewScanner(file)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, ";")
		for i := range fields {
			fields[i] = strings.TrimSpace(fields[i])
		}
		f(fields)
	}
	if err := sc.Err(); err != nil {
		log.Fatal(err)
	}
}

// hex parses the code point s, such as "0644".
func hex(s string) rune {
	r, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		log.Fatal(err)
	}
	return rune(r)
}

// keys gives the keys of m in ascending order.
func keys[V any](m map[rune]V) []rune {
	k := make([]rune, 0, len(m))
	for r := range m {
		k = append(k, r)
	}
	sort.Slice(k, func(i, j int) bool { return k[i] < k[j] })
	return k
}

// main reads the two UCD files and writes the joining types, the presentation forms and the lam-alef ligatures.
func main() {
	if len(os.Args) != 4 {
		log.Fatal("usage: go run gen_arabic.go <ArabicShaping.txt> <UnicodeData.txt> <out.go>")
	}
	// Step 1: the joining type of each code point in ArabicShaping.txt.
	join := map[rune]string{}
	lines(os.Args[1], func(f []string) { join[hex(f[0])] = f[2] })
	// Step 2: the presentation forms of each letter and the lam-alef ligatures, from the decompositions.
	forms := map[rune]*[4]rune{}
	lamAlef := map[rune]*[2]rune{}
	slot := map[string]int{"<isolated>": 0, "<final>": 1, "<initial>": 2, "<medial>": 3}
	lines(os.Args[2], func(f []string) {
		d := strings.Fields(f[5])
		if len(d) < 2 {
			return
		}
		i, ok := slot[d[0]]
		if !ok {
			return
		}
		c := hex(f[0])
		switch {
		case len(d) == 2:
			base := hex(d[1])
			if forms[base] == nil {
				forms[base] = &[4]rune{}
			}
			if forms[base][i] != 0 {
				log.Printf("U+%04X %s: keep U+%04X, skip U+%04X", base, d[0], forms[base][i], c)
				return
			}
			forms[base][i] = c
		case len(d) == 3 && d[1] == "0644" && c >= 0xFEF5 && c <= 0xFEFC:
			alef := hex(d[2])
			if lamAlef[alef] == nil {
				lamAlef[alef] = &[2]rune{}
			}
			lamAlef[alef][i] = c
		}
	})
	// Step 3: write the three tables as formatted Go source.
	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated from Unicode ArabicShaping.txt and UnicodeData.txt; DO NOT EDIT.\n\n")
	fmt.Fprintf(&b, "// Sources (Unicode %s):\n", version)
	fmt.Fprintf(&b, "// https://www.unicode.org/Public/%s/ucd/ArabicShaping.txt\n", version)
	fmt.Fprintf(&b, "// https://www.unicode.org/Public/%s/ucd/UnicodeData.txt\n\n", version)
	b.WriteString("package board\n\n")

	b.WriteString("// arabicJoin holds the Joining_Type of each code point that ArabicShaping.txt lists.\n")
	b.WriteString("// A code point that it does not list is T if it is Mn, Me or Cf, else U.\n")
	b.WriteString("var arabicJoin = map[rune]byte{")
	for i, r := range keys(join) {
		if i%6 == 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "0x%04X: '%s', ", r, join[r])
	}
	b.WriteString("\n}\n\n")

	b.WriteString("// arabicForms holds the presentation forms of a letter: isolated, final, initial, medial. 0 means no form.\n")
	b.WriteString("var arabicForms = map[rune][4]rune{\n")
	for _, r := range keys(forms) {
		f := forms[r]
		fmt.Fprintf(&b, "0x%04X: {%s, %s, %s, %s},\n", r, h(f[0]), h(f[1]), h(f[2]), h(f[3]))
	}
	b.WriteString("}\n\n")

	b.WriteString("// lamAlef holds the required lam-alef ligature for each alef: isolated, final.\n")
	b.WriteString("var lamAlef = map[rune][2]rune{\n")
	for _, r := range keys(lamAlef) {
		fmt.Fprintf(&b, "0x%04X: {0x%04X, 0x%04X},\n", r, lamAlef[r][0], lamAlef[r][1])
	}
	b.WriteString("}\n")

	src, err := format.Source(b.Bytes())
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(os.Args[3], src, 0o644); err != nil {
		log.Fatal(err)
	}
}

// h gives r as a Go hex literal, or "0" for no form.
func h(r rune) string {
	if r == 0 {
		return "0"
	}
	return fmt.Sprintf("0x%04X", r)
}
