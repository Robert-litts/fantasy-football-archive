import base64
import io
import json
import os
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout

import render_api_env


def base_item(**overrides):
    fields = {
        "BASE_CALLBACK_URL": "https://demboys.litts.xyz",
        "AUTH0_DOMAIN": "example.us.auth0.com",
        "AUTH0_CLIENT_ID": "client-123",
        "AUTH0_CLIENT_SECRET": "secret-abc",
        "ESPN_DATABASE_URL": "postgres://u:p@host:5434/espn?sslmode=disable",
    }
    fields.update(overrides)
    return {
        "title": "api",
        "fields": [
            {"label": key, "value": val}
            for key, val in fields.items()
        ],
    }


def parse_rendered(text):
    out = {}
    for line in text.splitlines():
        if not line or line.startswith("#"):
            continue
        k, v = line.split("=", 1)
        out[k] = v
    return out


class RenderAPIEnvTests(unittest.TestCase):
    def test_defaults_allowlist_masking_and_github_output(self):
        item = base_item(
            SLEEPER_DATABASE_URL="postgres://s:p@host:5434/sleeper?sslmode=disable",
            KEY="ssh-private-secret",
            HOST="1.2.3.4",
            CF_API_TOKEN="cf-secret",
            notesPlain="freeform\nmultiline note",
            SLEEPER_LEAGUE_ID="",
        )
        with tempfile.TemporaryDirectory() as tmp:
            in_path = os.path.join(tmp, "item.json")
            out_path = os.path.join(tmp, "api.env")
            gh_out = os.path.join(tmp, "gh_output")
            with open(in_path, "w", encoding="utf-8") as fh:
                json.dump(item, fh)

            stdout = io.StringIO()
            stderr = io.StringIO()
            with redirect_stdout(stdout), redirect_stderr(stderr):
                rc = render_api_env.main(
                    ["--input", in_path, "--output", out_path, "--github-output", gh_out, "--github-mask"]
                )

            self.assertEqual(rc, 0, stderr.getvalue())
            with open(out_path, "r", encoding="utf-8") as fh:
                rendered = fh.read()
            env = parse_rendered(rendered)

            self.assertEqual(env["PORT"], "'4000'")
            self.assertEqual(env["ENV"], "'production'")
            self.assertEqual(env["REDIS_ADDR"], "'redis-stack:6379'")
            self.assertEqual(env["REDIS_PASSWORD"], "")
            self.assertEqual(env["SLEEPER_SYNC_ENABLED"], "'false'")
            self.assertNotIn("SLEEPER_LEAGUE_ID", env)
            self.assertNotIn("KEY", env)
            self.assertNotIn("HOST", env)
            self.assertNotIn("CF_API_TOKEN", env)
            self.assertNotIn("notesPlain", env)

            # Secret values must never appear in stderr summary.
            self.assertNotIn("secret-abc", stderr.getvalue())
            self.assertNotIn("cf-secret", stderr.getvalue())

            # Every non-empty value (including filtered ones) and base64 payload must be masked.
            masks = stdout.getvalue()
            self.assertIn("::add-mask::secret-abc", masks)
            self.assertIn("::add-mask::ssh-private-secret", masks)
            self.assertIn("::add-mask::cf-secret", masks)
            self.assertIn("::add-mask::multiline note", masks)

            with open(gh_out, "r", encoding="utf-8") as fh:
                gh_lines = fh.read().strip().splitlines()
            self.assertEqual(len(gh_lines), 1)
            self.assertTrue(gh_lines[0].startswith("api_env_b64="))
            b64_val = gh_lines[0].split("=", 1)[1]
            self.assertIn(f"::add-mask::{b64_val}", masks)
            self.assertEqual(base64.b64decode(b64_val).decode("utf-8"), rendered)

            mode = os.stat(out_path).st_mode & 0o777
            self.assertEqual(mode, 0o600)

    def test_lossless_quoting_for_special_characters(self):
        self.assertEqual(render_api_env.format_env_value(""), "")
        self.assertEqual(render_api_env.format_env_value("a$FOO"), "'a$FOO'")
        self.assertEqual(render_api_env.format_env_value("abc # comment"), "'abc # comment'")
        self.assertEqual(
            render_api_env.format_env_value('{"Mark Jacobs":"Bob Smith"}'),
            '\'{"Mark Jacobs":"Bob Smith"}\'',
        )
        self.assertEqual(
            render_api_env.format_env_value("O'Brien's \"$100\" \\path"),
            '"O\'Brien\'s \\"\\$100\\" \\\\path"',
        )

    def test_validation_errors(self):
        cases = [
            ("missing AUTH0_CLIENT_SECRET", base_item(AUTH0_CLIENT_SECRET="")),
            ("missing ESPN_DATABASE_URL", base_item(ESPN_DATABASE_URL="")),
            ("missing AUTH0_DOMAIN and issuer", base_item(AUTH0_DOMAIN="")),
            (
                "sync enabled without user id",
                base_item(SLEEPER_SYNC_ENABLED="true", SLEEPER_DATABASE_URL="postgres://s"),
            ),
            (
                "sync enabled without sleeper dsn",
                base_item(SLEEPER_SYNC_ENABLED="true", SLEEPER_USER_ID="u1"),
            ),
            (
                "newline in allowed value",
                base_item(AUTH0_CLIENT_SECRET="bad\nvalue"),
            ),
        ]
        for name, item in cases:
            with self.subTest(name=name):
                with self.assertRaises(ValueError):
                    extracted, _ = render_api_env.parse_op_item(json.dumps(item))
                    render_api_env.resolve_and_validate(extracted)

    def test_fallbacks_accepted(self):
        item = {
            "fields": [
                {"label": "BASE_CALLBACK_URL", "value": "https://demboys.litts.xyz"},
                {"label": "AUTH0_ISSUER_URL", "value": "https://example.us.auth0.com/"},
                {"label": "AUTH0_CLIENT_ID", "value": "client-123"},
                {"label": "AUTH0_CLIENT_SECRET", "value": "secret-abc"},
                {"label": "DB_URL", "value": "postgres://fallback/espn"},
                {"label": "SLEEPER_SYNC_ENABLED", "value": "true"},
                {"label": "SLEEPER_USER_ID", "value": "u123"},
                {"label": "SLEEPER_SYNC_DATABASE_URL", "value": "postgres://writer/sleeper"},
            ]
        }
        extracted, _ = render_api_env.parse_op_item(json.dumps(item))
        resolved = render_api_env.resolve_and_validate(extracted)
        self.assertEqual(resolved["DB_URL"], "postgres://fallback/espn")
        self.assertEqual(resolved["SLEEPER_SYNC_DATABASE_URL"], "postgres://writer/sleeper")


if __name__ == "__main__":
    unittest.main()
