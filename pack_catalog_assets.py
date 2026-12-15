#!/usr/bin/env python3
"""Package existing gzip buckets without changing a single city record."""
import sys
import pathlib

source, dest = map(pathlib.Path, sys.argv[1:])
dest.mkdir(parents=True, exist_ok=True)
for old in dest.glob('part*.dat'):
    old.unlink()
buckets = sorted(source.glob('*.gz'))
assert len(buckets) == 1024, len(buckets)
rows, index, offset = [], 0, 0
name = f'part{index:02}.dat'
out = (dest / name).open('wb')
try:
    for bucket in buckets:
        blob = bucket.read_bytes()
        assert 0 < len(blob) <= 1 << 20
        if offset + len(blob) > 3 << 20:
            out.close()
            index += 1
            name = f'part{index:02}.dat'
            assert index < 100
            out = (dest / name).open('wb')
            offset = 0
        out.write(blob)
        rows.append(f'{bucket.name}\t{name}\t{offset}\t{len(blob)}\n')
        offset += len(blob)
finally:
    out.close()
(dest / 'index.tsv').write_text(''.join(rows), encoding='ascii')
print(f'Packed {len(rows)} buckets into {index+1} deployable assets')
