#!/bin/bash
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
for f in allCountries.zip countryInfo.txt; do
  curl --proto '=https' --proto-redir '=https' --retry 3 --max-time 300 -fSsL "https://download.geonames.org/export/dump/$f" -o "$tmp/$f"
done
if [[ -n ${GEONAMES_ARCHIVE_SHA256:-} ]]; then printf "%s  %s\n" "$GEONAMES_ARCHIVE_SHA256" "$tmp/allCountries.zip" | sha256sum -c -; fi
if [[ -n ${GEONAMES_COUNTRY_SHA256:-} ]]; then printf "%s  %s\n" "$GEONAMES_COUNTRY_SHA256" "$tmp/countryInfo.txt" | sha256sum -c -; fi
python3 build_geodata.py "$tmp/allCountries.zip" "$tmp/countryInfo.txt" geodata
test "$(du -sb geodata | cut -f1)" -lt 65000000
