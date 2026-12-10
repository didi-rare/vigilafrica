#!/usr/bin/env python3
"""
A local stand-in for data.humdata.org, for the boundary-load bench
(run.sh with MIRROR_CACHE set; task 4.6, decided 2026-12-10, P16).

On a home connection HDX's downloads run at about 0.6 MB/s (measured
2026-12-10: Burundi's 150 MB zip was 111 MB in when the loader's 3-minute
download limit stopped it), so DR Congo's 333 MB and Burundi's 150 MB zips
cannot load there at all, and the bench could not measure them. This serves
the archives a `boundary_manifest.py survey` already downloaded (its cache
directory) and answers `package_show` for each manifest dataset the way HDX
does, so the API image loads every country through its unchanged code path
(resolve, stream to disk, extract, parse, transaction) and only the network
is local. Memory and disk are what the bench measures; download times from
this mirror say nothing about HDX.

    python -I hdx-mirror.py index CACHE_DIR MANIFEST SURVEY_CSV INDEX_JSON
    python -I hdx-mirror.py serve INDEX_JSON CACHE_DIR CERT KEY [PORT]

`index` picks, for each HDX entry, the cached archive whose member matches the
manifest's member_sha256 (archives are untrusted downloads: read only through
zipfile, never extracted to disk), and records the resource id and
last_modified from the survey. `serve` answers
  GET /api/3/action/package_show?id=<hdx_dataset>
  GET /dl/<hdx_dataset>/<hdx_resource>
over HTTPS (default port 443) with the given certificate. Stdlib only.
"""

from __future__ import annotations

import csv
import hashlib
import json
import ssl
import sys
import zipfile
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import parse_qs, quote, urlsplit

HOST = "data.humdata.org"


def member_sha(path: Path, member: str) -> str | None:
    try:
        with zipfile.ZipFile(path) as zf:
            if member not in zf.namelist():
                return None
            h = hashlib.sha256()
            with zf.open(member) as fh:
                for chunk in iter(lambda: fh.read(1 << 20), b""):
                    h.update(chunk)
            return h.hexdigest()
    except (zipfile.BadZipFile, OSError):
        return None


def cmd_index(cache: Path, manifest: Path, survey: Path, out: Path) -> int:
    entries = json.loads(manifest.read_text(encoding="utf-8"))["countries"]
    rows = {r["code"]: r for r in csv.DictReader(survey.open(encoding="utf-8"))}
    index, missing = {}, []
    for e in entries:
        if e["source"] != "hdx-cod-ab":
            continue
        iso3 = e["member"].split("_")[0]
        found = None
        for p in sorted(cache.glob(f"{iso3}-*.bin")):
            if member_sha(p, e["member"]) == e["member_sha256"]:
                found = p.name
                break
        if not found:
            missing.append(e["code"])
            continue
        r = rows.get(e["code"], {})
        index[e["hdx_dataset"]] = {
            "code": e["code"], "file": found, "resource": e["hdx_resource"],
            "id": r.get("hdx_resource_id") or f"mirror-{iso3}",
            "last_modified": r.get("hdx_resource_last_modified") or "2026-12-08T00:00:00",
        }
    out.write_text(json.dumps(index, indent=1, sort_keys=True) + "\n", encoding="utf-8")
    print(f"indexed {len(index)} datasets; missing from the cache: {missing or 'none'}")
    return 1 if missing else 0


def cmd_serve(index_path: Path, cache: Path, cert: str, key: str, port: int) -> int:
    index = json.loads(index_path.read_text(encoding="utf-8"))

    class Handler(BaseHTTPRequestHandler):
        def _json(self, status: int, body: dict) -> None:
            data = json.dumps(body).encode()
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def do_GET(self) -> None:  # noqa: N802 (http.server's name)
            u = urlsplit(self.path)
            if u.path == "/api/3/action/package_show":
                ds = (parse_qs(u.query).get("id") or [""])[0]
                d = index.get(ds)
                if d is None:
                    self._json(404, {"success": False, "error": {"message": "Not found", "__type": "Not Found Error"}})
                    return
                url = f"https://{HOST}/dl/{quote(ds)}/{quote(d['resource'])}"
                self._json(200, {"success": True, "result": {"name": ds, "resources": [
                    {"id": d["id"], "name": d["resource"], "url": url, "last_modified": d["last_modified"]}]}})
                return
            parts = u.path.split("/")
            if len(parts) == 4 and parts[1] == "dl" and parts[2] in index and parts[3] == index[parts[2]]["resource"]:
                path = cache / index[parts[2]]["file"]
                self.send_response(200)
                self.send_header("Content-Type", "application/zip")
                self.send_header("Content-Length", str(path.stat().st_size))
                self.end_headers()
                with path.open("rb") as fh:
                    while chunk := fh.read(1 << 20):
                        self.wfile.write(chunk)
                return
            self._json(404, {"success": False})

        def log_message(self, fmt: str, *args) -> None:
            sys.stderr.write("mirror: " + (fmt % args) + "\n")

    srv = ThreadingHTTPServer(("0.0.0.0", port), Handler)
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    ctx.load_cert_chain(cert, key)
    srv.socket = ctx.wrap_socket(srv.socket, server_side=True)
    print(f"serving {len(index)} datasets on :{port}", flush=True)
    srv.serve_forever()
    return 0


def main(argv: list[str]) -> int:
    if len(argv) >= 5 and argv[0] == "index":
        return cmd_index(Path(argv[1]), Path(argv[2]), Path(argv[3]), Path(argv[4]))
    if len(argv) >= 5 and argv[0] == "serve":
        return cmd_serve(Path(argv[1]), Path(argv[2]), argv[3], argv[4], int(argv[5]) if len(argv) > 5 else 443)
    print(__doc__, file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
