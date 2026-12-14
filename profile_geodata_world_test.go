//go:build geodata

package main

import "testing"

func TestWorldGeographyOffline(t *testing.T) {
	for _, handle := range []string{"lisbon_pt", "lima_pe", "accra_gh", "tartu_ee", "tokyo_jp", "ushuaia_ar", "antarctica", "new_zealand"} {
		p, found, err := localGeography(handle)
		if err != nil || !found || p.Custom || len(p.Palettes) != 5 {
			t.Errorf("%s: found=%v, palettes=%d, err=%v", handle, found, len(p.Palettes), err)
		}
	}
}
