#!/usr/bin/env python3
"""Build a sharded index from the MEGA schema and the complete GeoNames class-P dump."""
import argparse
import gzip
import hashlib
import io
import json
import pathlib
import re
import sqlite3
import tempfile
import unicodedata
import zipfile
import zlib

p = argparse.ArgumentParser()
p.add_argument('cities', type=pathlib.Path)
p.add_argument('countries', type=pathlib.Path)
p.add_argument('output', type=pathlib.Path)
p.add_argument('--mega', type=pathlib.Path, required=True)
p.add_argument('--fixture', action='store_true')
a = p.parse_args()

def key(s):
    s = ''.join(c for c in unicodedata.normalize('NFKD', s).lower()
                if not unicodedata.combining(c))
    if not s.isascii() or not re.fullmatch(r"[a-z0-9 _.'’-]+", s.strip()):
        return ''
    s = re.sub(r'[^a-z0-9]', '', s)
    return s if 2 <= len(s) <= 32 and any(c.isalpha() for c in s) else ''

def keys(names):
    return list(dict.fromkeys(k for name in names if (k := key(name))))

def sha(path):
    with path.open('rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()

def bucket(k):
    return zlib.crc32(k.encode()) % 1024

countries = {}
for line in a.countries.read_text().splitlines():
    f = line.split('\t')
    if not line.startswith('#') and len(f) >= 5 and re.fullmatch('[A-Z]{2}', f[0]):
        countries[f[0]] = (f[1], f[4])
assert a.fixture or len(countries) >= 249, 'incomplete country roster'
mega = json.loads(a.mega.read_bytes())
assert mega['metadata']['schema_version'] == 1
assert a.fixture or len(mega['cities']) >= 41000
a.output.mkdir(parents=True, exist_ok=True)
with tempfile.TemporaryDirectory() as temp:
    db = sqlite3.connect(pathlib.Path(temp) / 'geo.db')
    db.executescript('''
      PRAGMA journal_mode=OFF; PRAGMA synchronous=OFF;
      CREATE TABLE names (
        bucket INTEGER, key TEXT, cc TEXT, rank INTEGER, id INTEGER, variants TEXT,
        PRIMARY KEY(bucket,key,cc)) WITHOUT ROWID;
    ''')
    pending = []
    place_count = 0

    def flush():
        db.executemany('''
          INSERT INTO names VALUES(?,?,?,?,?,?)
          ON CONFLICT(bucket,key,cc) DO UPDATE SET
            rank=excluded.rank, id=excluded.id, variants=excluded.variants
          WHERE excluded.rank>rank OR (excluded.rank=rank AND excluded.id<id)
            OR (excluded.id=id AND excluded.rank=rank)
        ''', pending)
        pending.clear()

    def add(cc, score, gid, aliases):
        variants = ','.join(aliases)
        pending.extend((bucket(k), k, cc, score, gid, variants) for k in aliases)
        if len(pending) > 40000:
            flush()

    def add_geoname(fields):
        cc, kind = fields[8], fields[7]
        names = keys((fields[1], fields[2], *fields[3].split(',')))[:5]
        population = int(fields[14] or '0')
        # A capital with missing population still beats a village sharing its name.
        score = max(population, 100000 if kind == 'PPLC' else 0)
        if names:
            add(cc, score, int(fields[0]), names)

    with zipfile.ZipFile(a.cities) as z, z.open('allCountries.txt') as raw:
        for line in io.TextIOWrapper(raw, encoding='utf-8'):
            f = line.rstrip('\n').split('\t')
            if len(f) == 19 and f[6] == 'P' and f[8] in countries:
                place_count += 1
                add_geoname(f)
    flush()

    # MEGA's provisional IDs and curated spellings enrich an existing same-country
    # place where possible. Unmatched records still enter as lowest-priority places.
    seed_count = 0
    merged = {}
    seen_megas = {}
    for i, row in enumerate(mega['cities'], 1):
        cc = row['country']
        preferred = keys((row['name'], *row['aliases']))[:5]
        if cc not in countries or not preferred:
            continue
        top = db.execute(
            'SELECT rank,id,variants FROM names WHERE bucket=? AND key=? AND cc=?',
            (bucket(preferred[0]), preferred[0], cc)).fetchone()
        if top:
            rank, gid, variants = top
            old = variants.split(',')
            prior = merged.get((cc, gid))
            if prior:
                _, old, earlier = prior
                preferred = earlier + preferred
            merged[(cc, gid)] = rank, old, list(dict.fromkeys(preferred))[:5]
        else:
            group = (cc, preferred[0])
            gid, earlier = seen_megas.get(group, (1000000000 + i, []))
            seen_megas[group] = gid, list(dict.fromkeys(earlier + preferred))[:5]
        seed_count += 1
    for (cc, gid), (rank, old, preferred) in merged.items():
        final = list(dict.fromkeys(preferred + old))[:5]
        for k in set(old).difference(final):
            db.execute('DELETE FROM names WHERE bucket=? AND key=? AND cc=? AND id=?',
                       (bucket(k), k, cc, gid))
        add(cc, rank, gid, final)
    for (cc, _), (gid, variants) in seen_megas.items():
        add(cc, 0, gid, variants)
    flush()

    for cc, (alpha3, name) in countries.items():
        row = mega['countries'].get(cc, {})
        for k in keys((cc, alpha3, name, *row.get('aliases', []))):
            pending.append((bucket(k), k, cc, -1, 0, ''))
    db.executemany('INSERT INTO names VALUES(?,?,?,?,?,?) ON CONFLICT(bucket,key,cc) DO NOTHING', pending)
    assert a.fixture or place_count > 4_000_000, 'truncated city archive'
    for b in range(1024):
        with (a.output / f'{b:03x}.gz').open('wb') as f, gzip.GzipFile(
            fileobj=f, filename='', mtime=0, compresslevel=6, mode='wb',
        ) as g:
            for k, cc, rank, gid, variants in db.execute(
                'SELECT key,cc,rank,id,variants FROM names WHERE bucket=? ORDER BY key,cc', (b,),
            ):
                g.write(f'{k}\t{cc}\t{rank}\t{gid}\t{variants}\n'.encode())

(a.output / 'SOURCE.txt').write_text(
    'GeoNames (https://www.geonames.org/), CC BY 4.0 '
    '(https://creativecommons.org/licenses/by/4.0/). Normalized and indexed.\n'
    f'allCountries.zip sha256 {sha(a.cities)}\ncountryInfo.txt sha256 {sha(a.countries)}\n'
    f'{len(countries)} countries or territories; {place_count} class-P records before name filtering\n'
    f'world_cities_mega.json sha256 {sha(a.mega)}; {seed_count} imported supplemental rows\n'
)
print((a.output / 'SOURCE.txt').read_text())
