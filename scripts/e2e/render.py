# SPDX-License-Identifier: GPL-3.0-only
# Copyright (C) 2026 Duality VPN
"""Writes the Xray configurations of the local end-to-end check (scripts/e2e/run.sh).

server: deploy/xray/config.json with the WebSocket path filled in and local ports. Two test-only
        additions let the tunnel reach the local test web server on 127.0.0.1, which the
        published rules drop like every loopback address: a routing rule for that one port ahead
        of the published rules, and a Freedom final rule that allows it (Xray-core 26.x also
        drops private addresses in Freedom on its own for Trojan inbounds). Every other loopback
        port is still dropped, and run.sh checks that.
client: a SOCKS inbound and the outbound the backend sends (backend-outbound.json), plus the
        test CA as a trusted certificate and, if given, a uTLS fingerprint.
"""

import argparse
import json
import pathlib
import string


def render_server(args: argparse.Namespace) -> dict:
    text = pathlib.Path(args.template).read_text()
    config = json.loads(string.Template(text).substitute(ws_path=args.ws_path))

    config["api"]["listen"] = f"127.0.0.1:{args.api_port}"
    inbound = next(entry for entry in config["inbounds"] if entry["protocol"] == "trojan")
    inbound["port"] = args.inbound_port

    test_target = {"ip": ["127.0.0.1"], "port": str(args.allow_port)}
    config["routing"]["rules"].insert(0, {"type": "field", **test_target, "outboundTag": "direct"})
    direct = next(entry for entry in config["outbounds"] if entry["tag"] == "direct")
    direct.setdefault("settings", {})["finalRules"] = [{"action": "allow", **test_target}]
    return config


def render_client(args: argparse.Namespace) -> dict:
    text = pathlib.Path(args.template).read_text()
    outbound = json.loads(string.Template(text).substitute(
        address="127.0.0.1",
        port=args.port,
        password=args.password,
        user_id=args.user_id,
        ws_path=args.ws_path,
        server_name=args.server_name,
    ))

    tls = outbound["streamSettings"]["tlsSettings"]
    tls["certificates"] = [{"usage": "verify", "certificateFile": args.ca}]
    if args.fingerprint != "none":
        tls["fingerprint"] = args.fingerprint

    return {
        "log": {"loglevel": "warning"},
        "inbounds": [{
            "listen": "127.0.0.1",
            "port": args.socks_port,
            "protocol": "socks",
            "settings": {"udp": True},
        }],
        "outbounds": [outbound, {"protocol": "freedom", "tag": "direct"}],
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    commands = parser.add_subparsers(dest="command", required=True)

    server = commands.add_parser("server")
    server.add_argument("--template", required=True)
    server.add_argument("--ws-path", required=True)
    server.add_argument("--inbound-port", type=int, required=True)
    server.add_argument("--api-port", type=int, required=True)
    server.add_argument("--allow-port", type=int, required=True)

    client = commands.add_parser("client")
    client.add_argument("--template", required=True)
    client.add_argument("--port", type=int, required=True)
    client.add_argument("--password", required=True)
    client.add_argument("--user-id", required=True)
    client.add_argument("--ws-path", required=True)
    client.add_argument("--server-name", required=True)
    client.add_argument("--ca", required=True)
    client.add_argument("--fingerprint", default="none")
    client.add_argument("--socks-port", type=int, required=True)

    args = parser.parse_args()
    config = render_server(args) if args.command == "server" else render_client(args)
    print(json.dumps(config, indent=2))


if __name__ == "__main__":
    main()
