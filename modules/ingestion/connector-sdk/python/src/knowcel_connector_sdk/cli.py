"""`knowcel-connector`: check a running connector service, or scaffold one."""

import argparse
import asyncio
import json
import os
import sys
from pathlib import Path

import httpx

from .scaffold import ScaffoldError, scaffold
from .testkit import check_service


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(prog="knowcel-connector", description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    check = commands.add_parser("check", help="check a running service against the contract")
    check.add_argument("url", help="base URL of the service, e.g. http://localhost:8080")
    check.add_argument(
        "--secret", default=os.environ.get("KNOWCEL_CONNECTOR_SECRET", ""), help="bearer secret"
    )
    check.add_argument("--settings", default="{}", help="valid settings of an instance, as JSON")
    check.add_argument(
        "--invalid",
        action="append",
        default=[],
        help="settings that must be rejected, as JSON (repeatable)",
    )
    new = commands.add_parser("new", help="scaffold a connector service in connectors/<name>")
    new.add_argument("name", help="lowercase letters, digits and _, starting with a letter")
    new.add_argument("--root", default=".", help="repository root (default: here)")
    args = parser.parse_args(argv)

    if args.command == "new":
        try:
            created = scaffold(Path(args.root), args.name)
        except ScaffoldError as err:
            print(err, file=sys.stderr)
            return 1
        print(f"created {created}; next: edit connector.py, then read docs/connectors.md")
        return 0

    try:
        info = asyncio.run(
            check_service(
                args.url,
                secret=args.secret,
                settings=json.loads(args.settings),
                invalid=[json.loads(i) for i in args.invalid],
            )
        )
    except (AssertionError, httpx.HTTPError) as err:
        print(f"FAIL {err}", file=sys.stderr)
        return 1
    print(f"ok   {info.kind} meets contract v1 ({', '.join(c.value for c in info.capabilities)})")
    return 0


if __name__ == "__main__":
    sys.exit(main())
