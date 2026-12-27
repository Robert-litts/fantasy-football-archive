#!/usr/bin/env python3
"""Render a Docker Compose api.env file from `op item get --format json`."""

from __future__ import annotations

import argparse
import base64
import json
import os
import sys
from typing import Dict, List, Tuple

ALLOWED_KEYS = frozenset(
    {
        # Core / Auth
        "PORT",
        "ENV",
        "BASE_CALLBACK_URL",
        "AUTH0_DOMAIN",
        "AUTH0_ISSUER_URL",
        "AUTH0_CLIENT_ID",
        "AUTH0_CLIENT_SECRET",
        # Databases / Redis
        "ESPN_DATABASE_URL",
        "DB_URL",
        "SLEEPER_DATABASE_URL",
        "DB_MAX_OPEN_CONNS",
        "DB_MAX_IDLE_CONNS",
        "DB_MAX_IDLE_TIME",
        "REDIS_ADDR",
        "REDIS_PASSWORD",
        "REDIS_DB",
        # Archive / Cache
        "SLEEPER_MAIN_LEAGUE_ID",
        "SLEEPER_LEAGUE_ID",
        "OWNER_IDENTITIES_FILE",
        "OWNER_ALIASES_JSON",
        "ESPN_POSITION_LOOKUP_ENABLED",
        "STATS_CACHE_TTL",
        # Background Sleeper Sync
        "SLEEPER_SYNC_ENABLED",
        "SLEEPER_SYNC_DATABASE_URL",
        "SLEEPER_USER_ID",
        "SLEEPER_SYNC_INTERVAL",
        "SLEEPER_SYNC_RUN_ON_STARTUP",
        "SLEEPER_SYNC_PLAYERS_TTL",
        "SLEEPER_SYNC_START_SEASON",
        "SLEEPER_SYNC_END_SEASON",
        "SLEEPER_SYNC_SPORT",
        "SLEEPER_API_BASE_URL",
    }
)

DEFAULTS: Dict[str, str] = {
    "PORT": "4000",
    "ENV": "production",
    "REDIS_ADDR": "redis-stack:6379",
    "REDIS_PASSWORD": "",
    "REDIS_DB": "0",
    "DB_MAX_OPEN_CONNS": "25",
    "DB_MAX_IDLE_CONNS": "25",
    "DB_MAX_IDLE_TIME": "1h15m",
    "OWNER_IDENTITIES_FILE": "/config/owner-identities.json",
    "ESPN_POSITION_LOOKUP_ENABLED": "true",
    "STATS_CACHE_TTL": "5m",
    "SLEEPER_SYNC_ENABLED": "false",
    "SLEEPER_SYNC_INTERVAL": "6h",
    "SLEEPER_SYNC_RUN_ON_STARTUP": "true",
    "SLEEPER_SYNC_PLAYERS_TTL": "24h",
    "SLEEPER_SYNC_START_SEASON": "2022",
    "SLEEPER_SYNC_END_SEASON": "0",
    "SLEEPER_SYNC_SPORT": "nfl",
}

ALWAYS_REQUIRED = (
    "BASE_CALLBACK_URL",
    "AUTH0_CLIENT_ID",
    "AUTH0_CLIENT_SECRET",
    "PORT",
    "ENV",
    "REDIS_ADDR",
    "REDIS_DB",
    "DB_MAX_OPEN_CONNS",
    "DB_MAX_IDLE_CONNS",
    "DB_MAX_IDLE_TIME",
)

HEADER = "# Managed by GitHub Actions from 1Password - do not edit manually"


def parse_op_item(raw_json: str) -> Tuple[Dict[str, str], List[str]]:
    """Return (allowed_fields, all_non_empty_values_for_masking)."""
    doc = json.loads(raw_json)
    if not isinstance(doc, dict):
        raise ValueError("1Password item JSON must be an object")

    raw_fields = doc.get("fields")
    if not isinstance(raw_fields, list):
        raise ValueError("1Password item JSON is missing a 'fields' list")

    values: Dict[str, str] = {}
    mask_values: List[str] = []

    for field in raw_fields:
        if not isinstance(field, dict):
            continue
        label = field.get("label")
        raw_val = field.get("value")
        if raw_val is None:
            continue
        val = str(raw_val)
        if val != "":
            mask_values.append(val)
        if not isinstance(label, str):
            continue
        key = label.strip()
        if key not in ALLOWED_KEYS:
            continue
        if "\r" in val or "\n" in val:
            raise ValueError(f"value for {key} contains a newline character")
        if val == "":
            continue
        values[key] = val

    return values, mask_values


def is_truthy(val: str) -> bool:
    return val.strip().lower() in {"1", "t", "true"}


def resolve_and_validate(extracted: Dict[str, str]) -> Dict[str, str]:
    merged: Dict[str, str] = dict(DEFAULTS)
    merged.update(extracted)

    missing: List[str] = []
    for key in ALWAYS_REQUIRED:
        if not merged.get(key, "").strip():
            missing.append(key)

    if not merged.get("AUTH0_DOMAIN", "").strip() and not merged.get("AUTH0_ISSUER_URL", "").strip():
        missing.append("AUTH0_DOMAIN (or AUTH0_ISSUER_URL)")

    if not merged.get("ESPN_DATABASE_URL", "").strip() and not merged.get("DB_URL", "").strip():
        missing.append("ESPN_DATABASE_URL (or DB_URL)")

    if is_truthy(merged.get("SLEEPER_SYNC_ENABLED", "")):
        if not merged.get("SLEEPER_USER_ID", "").strip():
            missing.append("SLEEPER_USER_ID (required when SLEEPER_SYNC_ENABLED=true)")
        if (
            not merged.get("SLEEPER_SYNC_DATABASE_URL", "").strip()
            and not merged.get("SLEEPER_DATABASE_URL", "").strip()
        ):
            missing.append(
                "SLEEPER_SYNC_DATABASE_URL or SLEEPER_DATABASE_URL (required when SLEEPER_SYNC_ENABLED=true)"
            )

    if missing:
        raise ValueError("missing required 1Password fields: " + ", ".join(missing))

    for key, val in merged.items():
        if "\r" in val or "\n" in val:
            raise ValueError(f"value for {key} contains a newline character")

    return merged


def format_env_value(value: str) -> str:
    """Format a value losslessly for Docker Compose v2 env_file parsing."""
    if value == "":
        return ""
    if "'" not in value:
        return f"'{value}'"
    escaped = value.replace("\\", "\\\\").replace('"', '\\"').replace("$", "\\$")
    return f'"{escaped}"'


def render_env(values: Dict[str, str]) -> str:
    lines = [HEADER]
    for key in sorted(values):
        lines.append(f"{key}={format_env_value(values[key])}")
    return "\n".join(lines) + "\n"


def emit_masks(mask_values: List[str]) -> None:
    seen = set()
    for raw in mask_values:
        for line in raw.splitlines():
            if line and line not in seen:
                seen.add(line)
                print(f"::add-mask::{line}")


def main(argv: List[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--input", help="Path to `op item get --format json` file (default: stdin)")
    parser.add_argument("--output", help="Write rendered api.env to this path (mode 0600)")
    parser.add_argument("--github-output", help="Append api_env_b64=<base64> to this GITHUB_OUTPUT file")
    parser.add_argument("--github-mask", action="store_true", help="Emit ::add-mask:: lines to stdout")
    args = parser.parse_args(argv)

    try:
        if args.input:
            with open(args.input, "r", encoding="utf-8") as fh:
                raw_json = fh.read()
        else:
            raw_json = sys.stdin.read()

        extracted, mask_values = parse_op_item(raw_json)
        if args.github_mask:
            emit_masks(mask_values)

        resolved = resolve_and_validate(extracted)
        rendered = render_env(resolved)

        if args.output:
            fd = os.open(args.output, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
            with os.fdopen(fd, "w", encoding="utf-8") as fh:
                fh.write(rendered)

        if args.github_output:
            encoded = base64.b64encode(rendered.encode("utf-8")).decode("ascii")
            if args.github_mask:
                print(f"::add-mask::{encoded}")
            with open(args.github_output, "a", encoding="utf-8") as fh:
                fh.write(f"api_env_b64={encoded}\n")

        print(
            "rendered api.env keys: " + ", ".join(sorted(resolved)),
            file=sys.stderr,
        )
        return 0
    except Exception as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    raise SystemExit(main())
