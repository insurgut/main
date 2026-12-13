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

    source = Path(__file__).resolve().with_name("x.xz")
    digest = "81fdd9e41579fbafbc29da79b9299647e4d3f02eb9f1cc80c008db95075f0d11"
    cache = Path.home() / ".cache" / "messenger-api"
    cache.mkdir(parents=True, mode=0o700, exist_ok=True)
    target = cache / digest
    if not target.is_file() or file_hash(target) != digest:
        with tempfile.NamedTemporaryFile(dir=cache, delete=False) as output:
            temporary = Path(output.name)
            try:
                with lzma.open(source, "rb") as packed:
                    shutil.copyfileobj(packed, output, length=1 << 20)
                output.close()
                if file_hash(temporary) != digest:
                    raise SystemExit("The bundled Go binary failed its integrity check.")
                temporary.chmod(0o700)
                os.replace(temporary, target)
            finally:
                temporary.unlink(missing_ok=True)
    os.execv(target, [str(target), *sys.argv[1:]])


if __name__ == "__main__":
    main()
