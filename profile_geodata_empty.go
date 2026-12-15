//go:build !geodata && assetdisk

package main

import (
	"os"
)

func assetDirectory() string {
	if s := os.Getenv("YECHAT_CATALOG_DIR"); s != "" {
		return s
	}
	return "catalog-assets"
}

var defaultAssets = os.DirFS(assetDirectory())
var defaultCatalog = newPackedGeography(defaultAssets)
var cityDataEnabled = hasPackedGeography(defaultAssets)

func embeddedGeography(name string) ([]byte, error) { return defaultCatalog.read(name) }
