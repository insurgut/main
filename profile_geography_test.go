package main

import (
	"bytes"
	"compress/gzip"
	"testing"
)

func TestGeographyWithoutCountrySuffix(t *testing.T) {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write([]byte("lima\tPE\t0\t1\tlima\nspringfield\tGB\t30000\t2\tspringfield\nspringfield\tUS\t100000\t3\tspringfield\ntinyplace\tCA\t0\t4\ttinyplace\ntinyplace\tUS\t0\t5\ttinyplace\n"))
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	read := func(string) ([]byte, error) { return out.Bytes(), nil }
	for name, want := range map[string]string{"springfield": "US", "tinyplace": "CA", "lima": "PE"} {
		got, ok, err := findCatalogPlace(name, "", read)
		if err != nil || !ok || got.country != want {
			t.Fatalf("%s: %+v %v %v", name, got, ok, err)
		}
	}
	for _, name := range []string{"springfield", "springfield_gb", "lima", "tinyplace"} {
		if p, ok, err := lookupGeography(name, read); err != nil || !ok || p.Custom || len(p.Palettes) != 5 {
			t.Fatalf("%s: %v %v %v", name, p, ok, err)
		}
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
