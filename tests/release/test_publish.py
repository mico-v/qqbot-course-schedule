"""Exercise the actual workflow publish shell with a fake GitHub CLI."""

import json
import os
from pathlib import Path
import subprocess
import tempfile
import textwrap
import unittest

ROOT = Path(__file__).resolve().parents[2]
PUBLISH_SHELL = textwrap.dedent(
    (ROOT / ".github/workflows/release.yml").read_text().rsplit("        run: |\n", 1)[1]
)
FAKE_GH = '''#!/usr/bin/env python3
import json, os, sys
args = sys.argv[1:]
with open(os.environ["FAKE_GH_LOG"], "a") as log:
    log.write(json.dumps(args) + "\\n")
if args[:2] == ["release", "view"]:
    if "isDraft" in args:
        state = os.environ["FAKE_GH_STATE"]
        if state == "missing": sys.exit(1)
        print("false" if state == "published" else "true")
    else:
        print("https://example.test/release")
elif args[:2] in (["release", "create"], ["release", "upload"]):
    pass
elif args[0] == "api":
    assert not any("/releases/tags/" in arg for arg in args), args
    if "--method" not in args:
        assert "--paginate" in args, args
        assert "repos/test/repo/releases" in args, args
        expected = '.[] | select(.tag_name == "' + os.environ["VERSION"] + '" and .draft) | .id'
        assert args[args.index("--jq") + 1] == expected, args
        print(os.environ["FAKE_DRAFT_IDS"].replace(",", "\\n"))
else:
    sys.exit("Unexpected gh command: " + repr(args))
'''


class PublishContracts(unittest.TestCase):
    def execute(self, state="missing", version="v0.0.1", identifiers="123"):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            executable = root / "gh"
            executable.write_text(FAKE_GH)
            executable.chmod(0o755)
            log = root / "calls.jsonl"
            for name in ("amd64.tar.gz", "arm64.tar.gz", "SHA256SUMS"):
                (root / name).touch()
            result = subprocess.run(
                ["bash", "-e", "-o", "pipefail", "-c", PUBLISH_SHELL],
                cwd=root, capture_output=True, text=True,
                env=dict(os.environ, PATH=str(root) + os.pathsep + os.environ["PATH"],
                         GH_TOKEN="unused-test-token", GH_REPO="test/repo", VERSION=version,
                         FAKE_GH_STATE=state, FAKE_DRAFT_IDS=identifiers,
                         FAKE_GH_LOG=str(log), GITHUB_STEP_SUMMARY=str(root / "summary")),
            )
            calls = [json.loads(line) for line in log.read_text().splitlines()]
            return result, calls

    def patch(self, calls):
        return [call for call in calls if "PATCH" in call]

    def test_new_stable_release_uses_numeric_draft_id(self):
        result, calls = self.execute()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertTrue(any(call[:2] == ["release", "create"] for call in calls))
        patch = self.patch(calls)
        self.assertEqual(len(patch), 1)
        self.assertIn("repos/test/repo/releases/123", patch[0])
        self.assertIn("make_latest=legacy", patch[0])
        self.assertIn("prerelease=false", patch[0])
        self.assertIn("draft=false", patch[0])

    def test_prerelease_does_not_become_latest(self):
        result, calls = self.execute(version="v0.0.1-rc.1")
        self.assertEqual(result.returncode, 0, result.stderr)
        patch = self.patch(calls)[0]
        self.assertIn("make_latest=false", patch)
        self.assertIn("prerelease=true", patch)

    def test_existing_draft_is_resumed_without_recreation(self):
        result, calls = self.execute(state="draft")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertFalse(any(call[:2] == ["release", "create"] for call in calls))
        self.assertTrue(any(call[:2] == ["release", "upload"] for call in calls))
        self.assertEqual(len(self.patch(calls)), 1)

    def test_published_release_is_never_overwritten(self):
        result, calls = self.execute(state="published")
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(len(calls), 1)

    def test_missing_duplicate_or_nonnumeric_draft_ids_cannot_publish(self):
        for identifiers in ("", "123,456", "RE_graphql_id", "../123"):
            with self.subTest(identifiers=identifiers):
                result, calls = self.execute(identifiers=identifiers)
                self.assertNotEqual(result.returncode, 0)
                self.assertEqual(self.patch(calls), [])


if __name__ == "__main__":
    unittest.main()
