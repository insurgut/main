//go:build !geodata && !assetdisk

package main

import (
	"embed"
	"io/fs"
)

// The host's Go runtime can build this directly from the deployed repository.
// The optional launcher isn't needed to make the world catalog available.
//
//go:embed catalog-assets/*
var geoAssetRoot embed.FS

func defaultCatalogAssets() fs.FS {
	f, e := fs.Sub(geoAssetRoot, "catalog-assets")
	if e != nil {
		panic(e)
	}
	return f
}

var defaultAssets = defaultCatalogAssets()
var defaultCatalog = newPackedGeography(defaultAssets)
var cityDataEnabled = hasPackedGeography(defaultAssets)

func embeddedGeography(name string) ([]byte, error) { return defaultCatalog.read(name) }
