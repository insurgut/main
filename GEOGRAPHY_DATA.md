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

Version 0.6.5 adds the project's supplied `world_cities_mega.json` (schema 1:
`countries` by ISO alpha-2, `cities` with `id`, `name`, `aliases`,
`country`, `flag_colors`, and provenance). The exact input is retained
compressed; its upstream-source warnings remain intact. GeoNames fills in
small places with no minimum population. Existing pinned flag palettes are
kept. Account handles remain ASCII and never require a country suffix.
Homonyms resolve to the highest population, or deterministic ISO order on ties.
Old manually suffixed handles still display their prior country where possible.

At most five supported spellings per place share a claim. A new claim checks
the normalized forms of both login names and active or revoked public names in
the same SQLite transaction. Existing names are not renamed or deleted.
