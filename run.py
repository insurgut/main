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
    digest = "7b2eae67d4a18110855f6796cfc52a7adedccdfa4afe256de5fb1a21c70de033"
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
                    for offset, name in [(53719712, 'part00.dat'), (66042208, 'part01.dat'), (93810816, 'part02.dat'), (10658688, 'part03.dat'), (72205856, 'part04.dat'), (50639936, 'part05.dat'), (38325312, 'part06.dat'), (29092672, 'part07.dat'), (44481696, 'part08.dat'), (87631072, 'part09.dat'), (62960768, 'part10.dat'), (59880096, 'part11.dat'), (19866368, 'part12.dat'), (16794592, 'part13.dat'), (96901696, 'part14.dat'), (26015232, 'part15.dat'), (7600544, 'part16.dat'), (84542944, 'part17.dat'), (32170112, 'part18.dat'), (78372896, 'part19.dat'), (90720864, 'part20.dat'), (75289152, 'part21.dat'), (22940064, 'part22.dat'), (41403232, 'part23.dat'), (56799680, 'part24.dat'), (35247680, 'part25.dat'), (13726592, 'part26.dat'), (81457504, 'part27.dat'), (47560640, 'part28.dat'), (69123744, 'part29.dat'), (7238752, 'part30.dat')]:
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

