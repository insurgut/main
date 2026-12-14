#!/bin/bash
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
seed=${1:-world_cities_mega.json.gz}
for f in allCountries.zip countryInfo.txt; do
  curl --proto '=https' --proto-redir '=https' --retry 3 --max-time 300 -fSsL "https://download.geonames.org/export/dump/$f" -o "$tmp/$f"
done
if [[ -n ${GEONAMES_ARCHIVE_SHA256:-} ]]; then printf '%s  %s\n' "$GEONAMES_ARCHIVE_SHA256" "$tmp/allCountries.zip" | sha256sum -c -; fi
if [[ -n ${GEONAMES_COUNTRY_SHA256:-} ]]; then printf '%s  %s\n' "$GEONAMES_COUNTRY_SHA256" "$tmp/countryInfo.txt" | sha256sum -c -; fi
gzip -dc "$seed" > "$tmp/world_cities_mega.json"
if [[ -n ${WORLD_CITIES_MEGA_SHA256:-} ]]; then printf '%s  %s\n' "$WORLD_CITIES_MEGA_SHA256" "$tmp/world_cities_mega.json" | sha256sum -c -; fi
python3 build_geodata.py "$tmp/allCountries.zip" "$tmp/countryInfo.txt" geodata --mega "$tmp/world_cities_mega.json"
test "$(du -sb geodata | cut -f1)" -lt 200000000
