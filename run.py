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

    sources = ('x00.xz', 'x01.xz', 'x02.xz', 'x03.xz', 'x04.xz', 'x05.xz', 'x06.xz', 'x07.xz', 'x08.xz', 'x09.xz', 'x10.xz', 'x11.xz', 'x12.xz', 'x13.xz', 'x14.xz', 'x15.xz', 'x16.xz', 'x17.xz', 'x18.xz', 'x19.xz', 'x20.xz', 'x21.xz', 'x22.xz', 'x23.xz', 'x24.xz', 'x25.xz', 'x26.xz', 'x27.xz', 'x28.xz', 'x29.xz', 'x30.xz', 'x31.xz', 'x32.xz', 'x33.xz', 'x34.xz')
    digest = "67eb864372a0d01aba95331418fb2a1bedb88deadf232a32a945d192dececb5c"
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
