"""Write a copy of a restore image that claims another macOS version.

From X30-installer-trust's mkipsw.py. Every entry is copied in order,
stored, with a correct CRC. The version and build strings are rewritten
in the plists that hold them:

  BuildManifest.plist   ProductVersion, ProductBuildVersion, and each
                        build identity's Info.BuildNumber
  Restore.plist         ProductVersion, ProductBuildVersion
  SystemVersion.plist   ProductVersion, ProductBuildVersion, and the
                        other version keys it has
  BootabilityBundle/Restore/Restore.plist and BuildManifest.plist, the same

No other byte changes: the components, their digests in the manifest,
and the disk images stay as Apple shipped them. Run with python3 -I.

Usage:
  fakever.py <src.ipsw> <dst.ipsw> <version> <build> [--only ENTRY]... [--small]

--only  rewrite only these entries (default: all of the above)
--small write only the small entries, for a cheap `x33 info` probe

Prints one JSON line per changed entry with the keys it changed.
"""

import json
import plistlib
import sys
import zipfile

CHUNK = 8 << 20
ENTRIES = [
    "BuildManifest.plist",
    "Restore.plist",
    "SystemVersion.plist",
    "BootabilityBundle/Restore/Restore.plist",
    "BootabilityBundle/Restore/BuildManifest.plist",
]


def rewrite(name, data, version, build):
    p = plistlib.loads(data)
    changed = {}

    def put(d, k, v, where):
        if k in d and d[k] != v:
            changed[where + k] = [d[k], v]
            d[k] = v

    put(p, "ProductVersion", version, "")
    put(p, "ProductBuildVersion", build, "")
    if name == "SystemVersion.plist":
        put(p, "ProductUserVisibleVersion", version, "")
    for i, ident in enumerate(p.get("BuildIdentities", [])):
        info = ident.get("Info", {})
        if "BuildNumber" in info and info["BuildNumber"] != build:
            changed.setdefault("BuildIdentities[*].Info.BuildNumber", [info["BuildNumber"], build])
            info["BuildNumber"] = build
    return plistlib.dumps(p, fmt=plistlib.FMT_XML), changed


def main():
    args = sys.argv[1:]
    src, dst, version, build, rest = args[0], args[1], args[2], args[3], args[4:]
    only, small = [], False
    while rest:
        if rest[0] == "--only":
            only.append(rest[1])
            rest = rest[2:]
        elif rest[0] == "--small":
            small = True
            rest = rest[1:]
        else:
            sys.exit(f"unknown flag {rest[0]}")
    targets = set(only or ENTRIES)
    with zipfile.ZipFile(src) as zin, zipfile.ZipFile(dst, "x", allowZip64=True) as zout:
        for info in zin.infolist():
            if small and info.file_size > (64 << 20) and info.filename not in targets:
                continue
            out = zipfile.ZipInfo(info.filename, date_time=info.date_time)
            out.external_attr = info.external_attr
            out.compress_type = zipfile.ZIP_STORED
            if info.is_dir():
                zout.writestr(out, b"")
                continue
            if info.filename in targets:
                data, changed = rewrite(info.filename, zin.read(info), version, build)
                zout.writestr(out, data)
                print(json.dumps({"entry": info.filename, "changed": changed}), flush=True)
                continue
            with zin.open(info) as r, zout.open(out, "w", force_zip64=True) as w:
                while True:
                    buf = r.read(CHUNK)
                    if not buf:
                        break
                    w.write(buf)


main()
