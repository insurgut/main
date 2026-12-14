package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"hash/crc32"
	"strconv"
	"strings"
	"sync/atomic"
)

type catalogPlace struct {
	country  string
	rank     int64
	id       string
	variants []string
}

// A small fixed-size cache for repeated profile and palette requests. It
// contains only results from the immutable, embedded public place catalog.
type geographyResult struct {
	handle  string
	country string
}

var geographyCache [4096]atomic.Pointer[geographyResult]

func localGeography(handle string) (appearanceOptions, bool, error) {
	if !cityDataEnabled || !stylePublicHandle.MatchString(handle) {
		return appearanceOptions{}, false, nil
	}
	slot := &geographyCache[crc32.ChecksumIEEE([]byte(handle))%uint32(len(geographyCache))]
	hit := slot.Load()
	if hit == nil || hit.handle != handle {
		place, found, err := lookupGeographyPlace(handle, embeddedGeography)
		if err != nil {
			return appearanceOptions{}, false, err
		}
		hit = &geographyResult{handle: handle}
		if found {
			hit.country = place.country
		}
		slot.Store(hit)
	}
	if hit.country == "" {
		return appearanceOptions{}, false, nil
	}
	return geographyPalette(hit.country), true, nil
}

func lookupGeography(handle string, read func(string) ([]byte, error)) (appearanceOptions, bool, error) {
	place, found, err := lookupGeographyPlace(handle, read)
	if err != nil || !found {
		return appearanceOptions{}, false, err
	}
	return geographyPalette(place.country), true, nil
}

func lookupGeographyPlace(handle string, read func(string) ([]byte, error)) (catalogPlace, bool, error) {
	// First try the nickname itself. An unqualified name never needs a country code.
	place, found, err := findCatalogPlace(catalogKey(handle), "", read)
	if err != nil || found {
		return place, found, err
	}
	// Existing manually suffixed handles still retain their previous country.
	if i := strings.LastIndexByte(handle, '_'); i > 1 && len(handle)-i == 3 {
		cc := strings.ToUpper(handle[i+1:])
		if _, ok := countryFlagColors[cc]; ok {
			return findCatalogPlace(catalogKey(handle[:i]), cc, read)
		}
	}
	return catalogPlace{}, false, nil
}

func findCatalogPlace(key, explicit string, read func(string) ([]byte, error)) (catalogPlace, bool, error) {
	if len(key) < 2 || len(key) > 32 {
		return catalogPlace{}, false, nil
	}
	raw, err := read(fmt.Sprintf("geodata/%03x.gz", crc32.ChecksumIEEE([]byte(key))%1024))
	if err != nil {
		return catalogPlace{}, false, err
	}
	z, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return catalogPlace{}, false, err
	}
	defer z.Close()
	scan := bufio.NewScanner(z)
	var winner catalogPlace
	for scan.Scan() {
		name, info, ok := strings.Cut(scan.Text(), "\t")
		if !ok || name < key {
			continue
		}
		if name > key {
			break
		}
		f := strings.Split(info, "\t")
		if len(f) != 4 || explicit != "" && f[0] != explicit {
			continue
		}
		rank, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil {
			return catalogPlace{}, false, err
		}
		candidate := catalogPlace{country: f[0], rank: rank, id: f[2]}
		if candidate.id != "0" {
			candidate.variants = strings.Split(f[3], ",")
		}
		// A country name/code uses its own flag even if a village borrows its name.
		if candidate.id == "0" {
			return candidate, true, nil
		}
		// Strongest place wins; ties use stable ISO-code order. No visitor sees a suffix.
		if winner.country == "" || candidate.rank > winner.rank {
			winner = candidate
		}
	}
	if err := scan.Err(); err != nil {
		return catalogPlace{}, false, err
	}
	return winner, winner.country != "", nil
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
