//go:build ignore

// Command gen_emoji writes emoji.go from Unicode emoji-data.txt.
// Download the file of Unicode 18.0.0 (the URL is in emoji.go) into a new folder <dir>, then run in board/:
//
//	go run gen_emoji.go <dir>/emoji-data.txt https://www.unicode.org/Public/18.0.0/ucd/emoji/emoji-data.txt 18.0.0 > emoji.go
package main

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// rng is a range of code points, lo to hi, both included.
type rng struct{ lo, hi uint32 }

// main reads emoji-data.txt and prints the extPict and emojiPres tables.
func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: go run gen_emoji.go <emoji-data.txt> <source URL> <version>")
		os.Exit(2)
	}
	// Step 1: read the code point ranges of each property.
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	props := map[string][]rng{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		cps, prop, ok := strings.Cut(line, ";")
		if !ok {
			continue
		}
		lo, hi, isRange := strings.Cut(strings.TrimSpace(cps), "..")
		if !isRange {
			hi = lo
		}
		a, err1 := strconv.ParseUint(lo, 16, 32)
		b, err2 := strconv.ParseUint(hi, 16, 32)
		if err1 != nil || err2 != nil || a > b {
			panic("bad line: " + sc.Text())
		}
		p := strings.TrimSpace(prop)
		props[p] = append(props[p], rng{uint32(a), uint32(b)})
	}
	if err := sc.Err(); err != nil {
		panic(err)
	}
	// Step 2: print the two tables.
	fmt.Printf("// Code generated from Unicode emoji-data.txt; DO NOT EDIT.\n\n")
	fmt.Printf("// Source: %s (Unicode %s).\n\n", os.Args[2], os.Args[3])
	fmt.Printf("package board\n\nimport \"unicode\"\n")
	table("extPict", "Extended_Pictographic", props["Extended_Pictographic"])
	table("emojiPres", "Emoji_Presentation", props["Emoji_Presentation"])
}

// table prints the unicode.RangeTable name for the property prop from the ranges rs.
func table(name, prop string, rs []rng) {
	if len(rs) == 0 {
		panic("no ranges for " + prop)
	}
	// Step 1: sort the ranges and merge the ones that touch.
	sort.Slice(rs, func(i, j int) bool { return rs[i].lo < rs[j].lo })
	var m []rng
	for _, r := range rs {
		if n := len(m); n > 0 && r.lo <= m[n-1].hi+1 {
			m[n-1].hi = max(m[n-1].hi, r.hi)
			continue
		}
		m = append(m, r)
	}
	// Step 2: split them into 16-bit and 32-bit ranges, and count the Latin-1 ranges.
	var r16, r32 []string
	latin := 0
	for _, r := range m {
		if r.lo <= 0xFFFF && r.hi > 0xFFFF {
			panic("range crosses 0xFFFF")
		}
		s := fmt.Sprintf("{0x%04x, 0x%04x, 1},", r.lo, r.hi)
		if r.hi <= 0xFFFF {
			r16 = append(r16, s)
			if r.hi <= unicode.MaxLatin1 {
				latin++
			}
		} else {
			r32 = append(r32, s)
		}
	}
	// Step 3: print the table.
	fmt.Printf("\n// %s holds the %s code points.\n", name, prop)
	fmt.Printf("var %s = &unicode.RangeTable{\n\tR16: []unicode.Range16{\n", name)
	for _, s := range r16 {
		fmt.Printf("\t\t%s\n", s)
	}
	fmt.Printf("\t},\n\tR32: []unicode.Range32{\n")
	for _, s := range r32 {
		fmt.Printf("\t\t%s\n", s)
	}
	fmt.Printf("\t},\n\tLatinOffset: %d,\n}\n", latin)
}
