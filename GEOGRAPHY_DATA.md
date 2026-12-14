# Offline place palette catalog

Country and inhabited-place data: [GeoNames](https://www.geonames.org/export/),
[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). Generated from the
official `allCountries.zip` and `countryInfo.txt` HTTPS archives; the build
normalizes display names, published ASCII/transliterated names and ASCII
alternate names, aggregates by country, and retains class P without a
population floor. `geodata/SOURCE.txt` records original archive SHA-256
digests and entry counts. GeoNames data are supplied as-is.

Run `bash build_geo.sh` from the server source directory and compile with
`go build -tags geodata`. Archive structure, ZIP CRC check on full streaming,
coverage checks and a shard-size cap fail closed. CI can supply
`GEONAMES_ARCHIVE_SHA256` and `GEONAMES_COUNTRY_SHA256` for exact pinned inputs.
