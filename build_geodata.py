#!/usr/bin/env python3
"""GeoNames CC BY 4.0; normalized and aggregated by (ASCII key, country)."""
import argparse,gzip,hashlib,io,pathlib,re,sqlite3,tempfile,unicodedata,zipfile,zlib
p=argparse.ArgumentParser();p.add_argument('cities',type=pathlib.Path);p.add_argument('countries',type=pathlib.Path);p.add_argument('output',type=pathlib.Path);p.add_argument('--fixture',action='store_true');a=p.parse_args()
def key(s):
 s=''.join(c for c in unicodedata.normalize('NFKD',s).lower() if not unicodedata.combining(c))
 if not s.isascii() or not re.fullmatch(r"[a-z0-9 _.'’-]+",s.strip()): return ''
 s=re.sub(r'[^a-z0-9]','',s)
 return s if 2<=len(s)<=32 and any(c.isalpha() for c in s) else ''
def sha(p):
 with p.open('rb') as f:return hashlib.file_digest(f,'sha256').hexdigest()
countries={}
for line in a.countries.read_text().splitlines():
 if line.startswith('#'):continue
 c=line.split('\t')
 if len(c)>=5 and re.fullmatch('[A-Z]{2}',c[0]):countries[c[0]]=(c[1],c[4])
assert a.fixture or len(countries)>=249, 'incomplete country roster'
a.output.mkdir(parents=True,exist_ok=True)
with tempfile.TemporaryDirectory() as temp:
 db=sqlite3.connect(pathlib.Path(temp)/'geo.db')
 db.executescript('PRAGMA journal_mode=OFF; PRAGMA synchronous=OFF; CREATE TABLE names (bucket INTEGER,key TEXT,cc TEXT,pop INTEGER,PRIMARY KEY(bucket,key,cc)) WITHOUT ROWID')
 pending=[]; place_count=0
 def flush():
  db.executemany('INSERT INTO names VALUES(?,?,?,?) ON CONFLICT(bucket,key,cc) DO UPDATE SET pop=max(pop,excluded.pop)',pending);pending.clear()
 with zipfile.ZipFile(a.cities) as z, z.open('allCountries.txt') as raw:
  for line in io.TextIOWrapper(raw,encoding='utf-8'):
   f=line.rstrip('\n').split('\t')
   if len(f)!=19 or f[6]!='P' or f[8] not in countries:continue
   place_count+=1
   pop=int(f[14] or '0')
   names={key(n) for n in (f[1],f[2],*f[3].split(','))}
   pending.extend((zlib.crc32(k.encode())%1024,k,f[8],pop) for k in names if k)
   if len(pending)>30000:flush()
 flush()
 for cc,(alpha3,name) in countries.items():
  for k in {cc.lower(),key(alpha3),key(name)}:
   if k:pending.append((zlib.crc32(k.encode())%1024,k,cc,-1))
 db.executemany('INSERT INTO names VALUES(?,?,?,?) ON CONFLICT(bucket,key,cc) DO UPDATE SET pop=-1',pending)
 assert a.fixture or place_count>4_000_000, 'truncated city archive'
 for bucket in range(1024):
  with (a.output/f'{bucket:03x}.gz').open('wb') as f,gzip.GzipFile(fileobj=f,filename='',mtime=0,compresslevel=6,mode='wb') as g:
   for k,cc,pop in db.execute('SELECT key,cc,pop FROM names WHERE bucket=? ORDER BY key,cc',(bucket,)):
    g.write(f'{k}\t{cc}\t{pop}\n'.encode())
(a.output/'SOURCE.txt').write_text(f'GeoNames (https://www.geonames.org/), CC BY 4.0 (https://creativecommons.org/licenses/by/4.0/). Normalized and aggregated.\nallCountries.zip sha256 {sha(a.cities)}\ncountryInfo.txt sha256 {sha(a.countries)}\n{len(countries)} countries or territories; {place_count} class-P records before name filtering\n')
print(a.output.joinpath('SOURCE.txt').read_text())
