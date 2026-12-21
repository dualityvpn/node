# SPDX-License-Identifier: GPL-3.0-only
# Copyright (C) 2026 Duality VPN
"""Test web server of the local end-to-end check (scripts/e2e/run.sh).

GET /blob returns the file given with --blob; POST /sink reads the body and answers with the
number of bytes it got. It listens on 127.0.0.1 only.
"""

import argparse
import http.server
import pathlib


def handler_for(blob: bytes) -> type[http.server.BaseHTTPRequestHandler]:
    class Handler(http.server.BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def do_GET(self) -> None:
            if self.path != "/blob":
                self.send_error(404)
                return
            self.send_response(200)
            self.send_header("Content-Type", "application/octet-stream")
            self.send_header("Content-Length", str(len(blob)))
            self.end_headers()
            self.wfile.write(blob)

        def do_POST(self) -> None:
            if self.path != "/sink":
                self.send_error(404)
                return
            remaining = int(self.headers.get("Content-Length", "0"))
            received = 0
            while remaining > 0:
                chunk = self.rfile.read(min(remaining, 1 << 16))
                if not chunk:
                    break
                received += len(chunk)
                remaining -= len(chunk)
            body = str(received).encode()
            self.send_response(200)
            self.send_header("Content-Type", "text/plain")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def log_message(self, format: str, *args: object) -> None:
            pass

    return Handler


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, required=True)
    parser.add_argument("--blob", required=True)
    args = parser.parse_args()

    blob = pathlib.Path(args.blob).read_bytes()
    server = http.server.ThreadingHTTPServer(("127.0.0.1", args.port), handler_for(blob))
    server.serve_forever()


if __name__ == "__main__":
    main()
