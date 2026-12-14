//go:build !geodata

package main

import "errors"

func embeddedGeography(_ string) ([]byte, error) {
	return nil, errors.New("offline geography data not bundled")
}

const cityDataEnabled = false
