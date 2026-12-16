"""Package a Navidrome plugin with stable entry order, timestamps and modes."""

import sys
from pathlib import Path
from zipfile import ZIP_STORED, ZipFile, ZipInfo

manifest, wasm, destination = map(Path, sys.argv[1:])
temporary = destination.with_suffix(".ndp.tmp")
root = manifest.parent
files = [("manifest.json", manifest), ("plugin.wasm", wasm)]
files.extend((name, root / name) for name in ("LICENSE", "NOTICE"))
files.extend((path.relative_to(root).as_posix(), path) for path in sorted((root / "licenses").glob("*.txt")))
with ZipFile(temporary, "w") as archive:
    for name, path in files:
        entry = ZipInfo(name, date_time=(1980, 1, 1, 0, 0, 0))
        entry.create_system = 3
        entry.external_attr = 0o100644 << 16
        archive.writestr(entry, path.read_bytes(), compress_type=ZIP_STORED)
temporary.replace(destination)
