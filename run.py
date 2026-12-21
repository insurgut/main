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
    digest = "66e018a3e490fcb1cbf18c010bec40c3b03465f6a445f02567569248a81c9d55"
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
                    for offset, name in [(53724576, 'part00.dat'), (66047072, 'part01.dat'), (93815680, 'part02.dat'), (10663552, 'part03.dat'), (72210720, 'part04.dat'), (50644800, 'part05.dat'), (38330176, 'part06.dat'), (29097536, 'part07.dat'), (44486560, 'part08.dat'), (87635936, 'part09.dat'), (62965632, 'part10.dat'), (59884960, 'part11.dat'), (19871232, 'part12.dat'), (16799456, 'part13.dat'), (96906560, 'part14.dat'), (26020096, 'part15.dat'), (7605408, 'part16.dat'), (84547808, 'part17.dat'), (32174976, 'part18.dat'), (78377760, 'part19.dat'), (90725728, 'part20.dat'), (75294016, 'part21.dat'), (22944928, 'part22.dat'), (41408096, 'part23.dat'), (56804544, 'part24.dat'), (35252544, 'part25.dat'), (13731456, 'part26.dat'), (81462368, 'part27.dat'), (47565504, 'part28.dat'), (69128608, 'part29.dat'), (7243616, 'part30.dat')]:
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

