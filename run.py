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
    digest = "10c70bce22774784a4f2b2db982f831eedcdf1d1ae2bd52541dd5df02f1f84d0"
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
                    for offset, name in [(53708256, 'part00.dat'), (66030752, 'part01.dat'), (93799360, 'part02.dat'), (10647232, 'part03.dat'), (72194400, 'part04.dat'), (50628480, 'part05.dat'), (38313856, 'part06.dat'), (29081216, 'part07.dat'), (44470240, 'part08.dat'), (87619616, 'part09.dat'), (62949312, 'part10.dat'), (59868640, 'part11.dat'), (19854912, 'part12.dat'), (16783136, 'part13.dat'), (96890240, 'part14.dat'), (26003776, 'part15.dat'), (7589088, 'part16.dat'), (84531488, 'part17.dat'), (32158656, 'part18.dat'), (78361440, 'part19.dat'), (90709408, 'part20.dat'), (75277696, 'part21.dat'), (22928608, 'part22.dat'), (41391776, 'part23.dat'), (56788224, 'part24.dat'), (35236224, 'part25.dat'), (13715136, 'part26.dat'), (81446048, 'part27.dat'), (47549184, 'part28.dat'), (69112288, 'part29.dat'), (7227296, 'part30.dat')]:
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

