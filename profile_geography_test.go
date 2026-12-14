package main

import (
	"bytes"
	"compress/gzip"
	"testing"
)

func TestGeographyStrictCrossCountryMatch(t *testing.T) {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write([]byte("lima\tPE\t0\nspringfield\tGB\t30000\nspringfield\tUS\t100000\n"))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	read := func(string) ([]byte, error) { return out.Bytes(), nil }
	if _, ok, _ := findGeography("springfield", "", read); ok {
		t.Fatal("ambiguous cross-country name matched")
	}
	if palette, ok, e := lookupGeography("springfield_us", read); e != nil || !ok || len(palette.Palettes) != 5 {
		t.Fatal(palette, ok, e)
	}
	if palette, ok, e := lookupGeography("lima", read); e != nil || !ok || palette.Custom {
		t.Fatal(palette, ok, e)
	}
}

func TestGeographyPalettesKeepAllPinnedFlagColors(t *testing.T) {
	if len(countryFlagColors) != 250 {
		t.Fatalf("country flag coverage: %d", len(countryFlagColors))
	}
	for country, flag := range countryFlagColors {
		p := geographyPalette(country)
		if len(p.Palettes) != 5 || len(flag) < 2 || len(flag) > 3 {
			t.Fatalf("%s: %v → %v", country, flag, p)
		}
		for _, color := range flag {
			if !huePattern.MatchString(color) {
				t.Fatalf("%s: invalid color %q", country, color)
			}
			found := false
			for _, slot := range p.Palettes[0] {
				found = found || slot == color
			}
			if !found {
				t.Fatalf("%s: dropped a real flag color: %v → %v", country, flag, p)
			}
		}
	}
}
