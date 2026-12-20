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
    digest = "0580659b9a2aedd45c1b230a7038912da7721fb887c407748ec988d702970c0c"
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
                    for offset, name in [(53707840, 'part00.dat'), (66030336, 'part01.dat'), (93798944, 'part02.dat'), (10646816, 'part03.dat'), (72193984, 'part04.dat'), (50628064, 'part05.dat'), (38313440, 'part06.dat'), (29080800, 'part07.dat'), (44469824, 'part08.dat'), (87619200, 'part09.dat'), (62948896, 'part10.dat'), (59868224, 'part11.dat'), (19854496, 'part12.dat'), (16782720, 'part13.dat'), (96889824, 'part14.dat'), (26003360, 'part15.dat'), (7588672, 'part16.dat'), (84531072, 'part17.dat'), (32158240, 'part18.dat'), (78361024, 'part19.dat'), (90708992, 'part20.dat'), (75277280, 'part21.dat'), (22928192, 'part22.dat'), (41391360, 'part23.dat'), (56787808, 'part24.dat'), (35235808, 'part25.dat'), (13714720, 'part26.dat'), (81445632, 'part27.dat'), (47548768, 'part28.dat'), (69111872, 'part29.dat'), (7226880, 'part30.dat')]:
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

