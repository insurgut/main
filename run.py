import hashlib
import lzma
import os
import platform
import shutil
import sys
import tempfile
from pathlib import Path


def file_hash(path):
    digest = hashlib.sha256()
    with path.open("rb") as file:
        for chunk in iter(lambda: file.read(1 << 20), b""):
            digest.update(chunk)
    return digest.hexdigest()


def main():
    if sys.platform != "linux" or platform.machine() not in ("x86_64", "amd64"):
        raise SystemExit("The bundled Go server requires Linux x86-64. Select the Go runtime and run main.go on other platforms.")

    sources = ('x00.xz', 'x01.xz', 'x02.xz', 'x03.xz', 'x04.xz', 'x05.xz')
    digest = "ca7da76b557516a1f9d59bc450094231300f9d57ce7e5528d1098b068ca6edc5"
    cache = Path.home() / ".cache" / "messenger-api"
    cache.mkdir(parents=True, mode=0o700, exist_ok=True)
    target = cache / digest
    if not target.is_file() or file_hash(target) != digest:
        with tempfile.NamedTemporaryFile(dir=cache, delete=False) as output:
            temporary = Path(output.name)
            try:
                for part in sources:
                    with lzma.open(Path(__file__).resolve().with_name(part), "rb") as packed:
                        shutil.copyfileobj(packed, output, length=1 << 20)
                output.close()
                # Restore embedded catalog bytes from the matching external catalog.
                with temporary.open("r+b") as image:
                    for offset, name in [(53708544, 'part00.dat'), (66031040, 'part01.dat'), (93799648, 'part02.dat'), (10647520, 'part03.dat'), (72194688, 'part04.dat'), (50628768, 'part05.dat'), (38314144, 'part06.dat'), (29081504, 'part07.dat'), (44470528, 'part08.dat'), (87619904, 'part09.dat'), (62949600, 'part10.dat'), (59868928, 'part11.dat'), (19855200, 'part12.dat'), (16783424, 'part13.dat'), (96890528, 'part14.dat'), (26004064, 'part15.dat'), (7589376, 'part16.dat'), (84531776, 'part17.dat'), (32158944, 'part18.dat'), (78361728, 'part19.dat'), (90709696, 'part20.dat'), (75277984, 'part21.dat'), (22928896, 'part22.dat'), (41392064, 'part23.dat'), (56788512, 'part24.dat'), (35236512, 'part25.dat'), (13715424, 'part26.dat'), (81446336, 'part27.dat'), (47549472, 'part28.dat'), (69112576, 'part29.dat'), (7227584, 'part30.dat')]:
                        image.seek(offset)
                        image.write((Path(__file__).resolve().parent / "catalog-assets" / name).read_bytes())
                if file_hash(temporary) != digest:
                    raise SystemExit("The bundled Go binary failed its integrity check.")
                temporary.chmod(0o700)
                os.replace(temporary, target)
            finally:
                temporary.unlink(missing_ok=True)
    os.environ.setdefault("YECHAT_CATALOG_DIR", str(Path(__file__).resolve().with_name("catalog-assets")))
    os.execv(target, [str(target), *sys.argv[1:]])


if __name__ == "__main__":
    main()

