//go:build geodata

package main

import "embed"

//go:embed geodata/*.gz geodata/SOURCE.txt
var geographyFS embed.FS

func embeddedGeography(name string) ([]byte, error) { return geographyFS.ReadFile(name) }

const cityDataEnabled = true
