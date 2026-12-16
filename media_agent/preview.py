import json
import mimetypes
import re
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import unquote, urlsplit
from uuid import uuid4


STATIC = Path(__file__).with_name("web")
MIME = {".js": "text/javascript", ".vtt": "text/vtt", ".srt": "text/plain"}


def byte_range(header, size):
    match = re.fullmatch(r"bytes=(\d*)-(\d*)", header)
    if not match or not any(match.groups()) or not size:
        raise ValueError("Invalid byte range.")
    first, last = match.groups()
    start = int(first) if first else max(0, size - int(last))
    end = min(int(last), size - 1) if first and last else size - 1
    if not 0 <= start <= end:
        raise ValueError("Unsatisfiable byte range.")
    return start, end


def version_labels(project):
    """Only current pointers get the working and approved badges."""
    from workflow import connect, rows
    labels = {}
    titles = {"source": "Source", "trial": "Trial", "preview": "Preview", "delivery": "Delivery"}
    with connect(project) as db:
        for item in rows(db, "SELECT title,working,approved FROM works"):
            for role, label in (("working", "Working"), ("approved", "Approved")):
                if item[role]:
                    labels.setdefault(item[role], []).append(f"{item['title']} · {label}")
        for item in rows(db, "SELECT DISTINCT w.title,m.version,m.role FROM marks m "
                             "JOIN works w ON w.id=m.work WHERE m.role NOT IN ('approved','working')"):
            label = titles.get(item["role"])
            if label:
                labels.setdefault(item["version"], []).append(f"{item['title']} · {label}")
    return labels


def serve(project, after, before, port, *, editions=None, allowed=None, library=None, stamps=None):
    prefix = f"/{uuid4().hex}/"
    records = project.history() if allowed is None else allowed
    if editions is None:
        labels = version_labels(project)
    else:
        from edition_report import describe
        labels = {}
        item = editions["work"]
        for role,title in (("working","Working"),("approved","Approved")):
            if item[role]:
                labels.setdefault(item[role],[]).append(title)
        editions["summary"] = {r["id"]:describe(r) for r in records}
    by_id = {record["id"]: record for record in records}
    payload = json.dumps({
        "project": project.title,
        "editions": editions,
        **({"library":library} if library is not None else {}),
        "before": before["id"] if before else None,
        "after": after["id"],
        "versions": [
            {
                "id": record["id"], "operation": record["operation"], "artifact": record["artifact"],
                "sidecars": record["sidecars"], "kind": record["verification"]["kind"],
                "seconds": record["verification"].get("seconds"),
                "labels": labels.get(record["id"], []),
            } for record in records
        ],
    }, ensure_ascii=False).encode("utf-8")

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, fmt, *args):
            # Desktop callers may pipe stderr without a reader. Access logs can block
            # response headers after a few dozen range requests and leak review URLs.
            pass

        def send_headers(self, status, mime, length):
            self.send_response(status)
            self.send_header("Content-Type", mime)
            self.send_header("Content-Length", str(length))
            self.send_header("X-Content-Type-Options", "nosniff")
            self.send_header("Cache-Control", "no-store")
            self.send_header("Content-Security-Policy",
                             "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")

        def do_HEAD(self):
            self.respond(body=False)

        def do_GET(self):
            self.respond(body=True)

        def respond(self, body):
            address = self.server.server_port
            if self.headers.get("Host") not in (f"127.0.0.1:{address}", f"localhost:{address}"):
                self.send_error(403)
                return
            url = unquote(urlsplit(self.path).path)
            if not url.startswith(prefix):
                self.send_error(404)
                return
            url = "/" + url[len(prefix):]
            if url == "/versions.json":
                self.send_headers(200, "application/json; charset=utf-8", len(payload))
                self.end_headers()
                if body:
                    self.wfile.write(payload)
                return
            static = {"/": "index.html", "/preview.css": "preview.css", "/preview.js": "preview.js",
                      "/deep.css": "deep.css", "/deep.js": "deep.js",
                      "/editions.js": "editions.js", "/editions.css": "editions.css"}
            if library is not None:
                static={"/":"library.html","/library.css":"library.css","/library.js":"library.js"}
            if url in static:
                path = STATIC / static[url]
            else:
                parts = url.split("/")
                if len(parts) != 4 or parts[1] != "media" or parts[2] not in by_id:
                    self.send_error(404)
                    return
                try:
                    path = project.artifact(by_id[parts[2]], parts[3])
                    if stamps is not None:
                        from library_catalog import stamp
                        if stamps.get(path)!=stamp(path):
                            self.send_error(409)
                            return
                except (ValueError, OSError):
                    self.send_error(404)
                    return
            try:
                stream = path.open("rb")
            except OSError:
                self.send_error(404)
                return
            with stream:
                size = path.stat().st_size
                content_type = MIME.get(path.suffix) or mimetypes.guess_type(path)[0]
                content_type = content_type or "application/octet-stream"
                if content_type.startswith("text/"):
                    content_type += "; charset=utf-8"
                header = self.headers.get("Range")
                start, end = 0, size - 1
                if header is not None:
                    try:
                        start, end = byte_range(header, size)
                    except ValueError:
                        self.send_headers(416, content_type, 0)
                        self.send_header("Content-Range", f"bytes */{size}")
                        self.end_headers()
                        return
                length = end - start + 1
                self.send_headers(206 if header else 200, content_type, length)
                self.send_header("Accept-Ranges", "bytes")
                if header:
                    self.send_header("Content-Range", f"bytes {start}-{end}/{size}")
                self.end_headers()
                if body:
                    stream.seek(start)
                    try:
                        while length and (chunk := stream.read(min(length, 262144))):
                            self.wfile.write(chunk)
                            length -= len(chunk)
                    except (BrokenPipeError, ConnectionResetError):
                        pass

    with ThreadingHTTPServer(("127.0.0.1", port), Handler) as server:
        print(f"http://127.0.0.1:{server.server_port}{prefix}", flush=True)
        server.serve_forever()
