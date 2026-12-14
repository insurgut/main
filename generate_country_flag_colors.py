import collections as C, ctypes as T, hashlib, io, json, re, struct, sys, urllib.request as U, zipfile
from pathlib import Path
PIN="7aa5b2bdddd570ece62c812c0cb588ccdc099e2e"
BASE=f"https://codeload.github.com/lipis/flag-icons/zip/{PIN}"
def download(url):
    return U.urlopen(url,timeout=30).read()
R=T.CDLL('librsvg-2.so.2'); G=T.CDLL('libgobject-2.0.so.0'); CA=T.CDLL('libcairo.so.2')
P=T.c_void_p; I=T.c_int
def setup(lib, n, restype, *args):
    fn=getattr(lib,n);fn.restype=restype;fn.argtypes=args;return fn
class Rect(T.Structure):
    _fields_=[(field,T.c_double) for field in ('x','y','width','height')]
new=setup(R,'rsvg_handle_new_from_data',P,T.c_char_p,T.c_size_t,P)
render=setup(R,'rsvg_handle_render_document',I,P,P,T.POINTER(Rect),P)
surface=setup(CA,'cairo_image_surface_create',P,I,I,I)
create=setup(CA,'cairo_create',P,P)
flush=setup(CA,'cairo_surface_flush',None,P)
get=setup(CA,'cairo_image_surface_get_data',P,P)
stride=setup(CA,'cairo_image_surface_get_stride',I,P)
destroy=setup(CA,'cairo_destroy',None,P)
free=setup(CA,'cairo_surface_destroy',None,P)
unref=setup(G,'g_object_unref',None,P)
def palette(svg):
    h=new(svg,len(svg),None);assert h
    w,ht=240,180
    s=surface(0,w,ht); c=create(s)
    try:
        assert render(h,c,T.byref(Rect(0,0,w,ht)),None)
        flush(s); raw=T.string_at(get(s),stride(s)*ht)
        assert stride(s)==4*w
        hist=C.Counter((p>>16&255,p>>8&255,p&255) for (p,) in struct.iter_unpack("=I",raw) if p>>24==255)
    finally:
        destroy(c);free(s);unref(h)
    selected=[]
    count=sum(hist.values())
    for rgb,n in hist.most_common():
        if n < max(10,count*.003): break
        if all(sum((a-b)**2 for a,b in zip(rgb,k))>=45**2 for k in selected): selected.append(rgb)
        if len(selected)==3: break
    assert len(selected)>=2,selected
    return ["#%02X%02X%02X" % c for c in selected]

if __name__=='__main__':
    flags=download(BASE)
    geo=download("https://download.geonames.org/export/dump/countryInfo.txt")
    z=zipfile.ZipFile(io.BytesIO(flags))
    iso={x["alpha_2"] for x in json.loads(Path('/usr/share/iso-codes/json/iso_3166-1.json').read_text())['3166-1']}
    geocodes={line.split("\t")[0] for line in geo.decode("utf-8").splitlines() if re.match(r'^[A-Z]{2}\t',line)}
    members={m.rsplit('/',1)[1][:-4].upper():m for m in z.namelist() if '/flags/4x3/' in m and m.endswith('.svg')}
    codes=iso|(geocodes-{'AN','CS'}) # GeoNames retains two retired historical entries
    assert not codes-members.keys(),sorted(codes-members.keys())
    print(f'// Code generated from flag-icons v7.5.0 ({PIN[:12]}), MIT. DO NOT EDIT.')
    print('// Country palettes retain 2–3 visually distinct, most prevalent opaque SVG colors.')
    print('package main\n\nvar countryFlagColors = map[string][]string{')
    for code in sorted(codes):
        print(f'\t"{code}": {{'+', '.join(json.dumps(v) for v in palette(z.read(members[code])))+'},')
    print('}')
    print(f'iso={len(iso)} geonames={len(geocodes)} union={len(codes)} flag_archive_sha256={hashlib.sha256(flags).hexdigest()} country_info_sha256={hashlib.sha256(geo).hexdigest()}',file=sys.stderr)
