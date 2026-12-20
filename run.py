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
    digest = "079831783c0056df92e97a3d719910fc1653a2bbb91ef75f8be1dda083b8278d"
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
                    for offset, name in [(53714080, 'part00.dat'), (66036576, 'part01.dat'), (93805184, 'part02.dat'), (10653056, 'part03.dat'), (72200224, 'part04.dat'), (50634304, 'part05.dat'), (38319680, 'part06.dat'), (29087040, 'part07.dat'), (44476064, 'part08.dat'), (87625440, 'part09.dat'), (62955136, 'part10.dat'), (59874464, 'part11.dat'), (19860736, 'part12.dat'), (16788960, 'part13.dat'), (96896064, 'part14.dat'), (26009600, 'part15.dat'), (7594912, 'part16.dat'), (84537312, 'part17.dat'), (32164480, 'part18.dat'), (78367264, 'part19.dat'), (90715232, 'part20.dat'), (75283520, 'part21.dat'), (22934432, 'part22.dat'), (41397600, 'part23.dat'), (56794048, 'part24.dat'), (35242048, 'part25.dat'), (13720960, 'part26.dat'), (81451872, 'part27.dat'), (47555008, 'part28.dat'), (69118112, 'part29.dat'), (7233120, 'part30.dat')]:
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

