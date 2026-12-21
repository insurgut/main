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
    digest = "15330d657fb5e0ffcc2740e30ca808ba85e8d6068ca086ed43d40a7154faa40e"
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
                    for offset, name in [(53719840, 'part00.dat'), (66042336, 'part01.dat'), (93810944, 'part02.dat'), (10658816, 'part03.dat'), (72205984, 'part04.dat'), (50640064, 'part05.dat'), (38325440, 'part06.dat'), (29092800, 'part07.dat'), (44481824, 'part08.dat'), (87631200, 'part09.dat'), (62960896, 'part10.dat'), (59880224, 'part11.dat'), (19866496, 'part12.dat'), (16794720, 'part13.dat'), (96901824, 'part14.dat'), (26015360, 'part15.dat'), (7600672, 'part16.dat'), (84543072, 'part17.dat'), (32170240, 'part18.dat'), (78373024, 'part19.dat'), (90720992, 'part20.dat'), (75289280, 'part21.dat'), (22940192, 'part22.dat'), (41403360, 'part23.dat'), (56799808, 'part24.dat'), (35247808, 'part25.dat'), (13726720, 'part26.dat'), (81457632, 'part27.dat'), (47560768, 'part28.dat'), (69123872, 'part29.dat'), (7238880, 'part30.dat')]:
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

