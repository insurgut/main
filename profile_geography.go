package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"hash/crc32"
	"strconv"
	"strings"
)

func localGeography(handle string) (appearanceOptions, bool, error) {
	return lookupGeography(handle, embeddedGeography)
}

func lookupGeography(handle string, read func(string) ([]byte, error)) (appearanceOptions, bool, error) {
	k := catalogKey(handle)
	// Country qualification is deliberately explicit, e.g. springfield_us.
	base, cc, qualified := handle, "", false
	if i := strings.LastIndexByte(handle, '_'); i > 1 && len(handle)-i == 3 {
		left, right := handle[:i], handle[i+1:]
		if right[0] >= 'a' && right[0] <= 'z' && right[1] >= 'a' && right[1] <= 'z' {
			base, cc, qualified = left, strings.ToUpper(right), true
		}
	}
	if qualified {
		country, found, err := findGeography(catalogKey(base), cc, read)
		if err != nil {
			return appearanceOptions{}, false, err
		}
		if found {
			return geographyPalette(country), true, nil
		}
	}
	country, found, err := findGeography(k, "", read)
	if err != nil || !found {
		return appearanceOptions{}, false, err
	}
	return geographyPalette(country), true, nil
}

func findGeography(key, explicit string, read func(string) ([]byte, error)) (string, bool, error) {
	raw, err := read(fmt.Sprintf("geodata/%03x.gz", crc32.ChecksumIEEE([]byte(key))%1024))
	if err != nil {
		return "", false, err
	}
	z, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return "", false, err
	}
	defer z.Close()
	scan := bufio.NewScanner(z)
	winner := ""
	top, runner := int64(-1), int64(-1)
	for scan.Scan() {
		name, info, ok := strings.Cut(scan.Text(), "\t")
		if !ok || name < key {
			continue
		}
		if name > key {
			break
		}
		code, pstr, ok := strings.Cut(info, "\t")
		if !ok {
			continue
		}
		pop, err := strconv.ParseInt(pstr, 10, 64)
		if err != nil {
			continue
		}
		if explicit != "" {
			if explicit == code {
				return code, true, nil
			}
			continue
		}
		if pop == -1 {
			return code, true, nil
		}
		if pop > top {
			winner, top, runner = code, pop, top
		} else if pop > runner {
			runner = pop
		}
	}
	if err := scan.Err(); err != nil {
		return "", false, err
	}
	return winner, winner != "" && (runner < 0 || top > 0 && top >= 10*max(1, runner)), nil
}

func geographyPalette(code string) appearanceOptions {
	colors := countryFlagColors[code]
	if len(colors) == 2 {
		a, b := colors[0], colors[1]
		return appearanceOptions{Palettes: [][]string{{a, b}, {b, a}, {a, b, a}, {b, a, b}, {a, a, b}}}
	}
	if len(colors) != 3 {
		colors = placeTonesByCountry[code]
	}
	if len(colors) != 3 {
		// Deterministic neutral fallback, not represented as flag colors.
		n := crc32.ChecksumIEEE([]byte(code))
		r, g, b := 70+n%110, 70+(n>>8)%110, 70+(n>>16)%110
		colors = []string{fmt.Sprintf("#%02X%02X%02X", r, g, b), "#F8FAFF", fmt.Sprintf("#%02X%02X%02X", r/2, g/2, b/2)}
	}
	return appearanceOptions{Palettes: catalogPalettes(colors)}
}
