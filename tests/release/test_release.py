"""Black-box contracts for release packaging helpers; no network or build needed."""

import importlib.util
import json
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location("licenses", ROOT / "scripts/collect-licenses.py")
LICENSES = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(LICENSES)


class ReleaseContracts(unittest.TestCase):
    def test_versions(self):
        for version in ("v0.0.0", "v1.2.3", "v10.20.30", "v1.2.3-alpha.1",
                        "v1.2.3-beta.12", "v1.2.3-rc.1"):
            self.assertEqual(self.validate(version), 0, version)
        for version in ("", "1.2.3", "v01.2.3", "v1.02.3", "v1.2.03", "v1.2",
                        "v1.2.3-rc.0", "v1.2.3-rc.01", "v1.2.3-dev.1", "v1.2.3+build",
                        "v1.2.3\n", "v1.2.3;echo bad", "../v1.2.3"):
            self.assertNotEqual(self.validate(version), 0, repr(version))

    def validate(self, version):
        return subprocess.run(
            ["bash", "-c", 'source "$1"; validate_release_version "$2"',
             "test", str(ROOT / "scripts/release-common.sh"), version],
            capture_output=True,
        ).returncode

    def test_json_stream(self):
        values = [{"Module": {"Path": "example.org/module"}}, {"Standard": True}]
        self.assertEqual(list(LICENSES.json_stream(" \n".join(map(json.dumps, values)))), values)
        self.assertEqual(list(LICENSES.json_stream(" \n")), [])
        with self.assertRaises(json.JSONDecodeError):
            list(LICENSES.json_stream('{"Module":'))

    def test_notices_keep_original_text_and_ignore_source(self):
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "source"
            target = Path(directory) / "target"
            source.mkdir()
            for name in ("LICENSE", "LICENSE-GO", "Licence.txt", "COPYING.md", "NOTICE", "AUTHORS"):
                (source / name).write_text(f"Original {name}\n")
            (source / "LICENSES").mkdir()
            (source / "LICENSES/dependency.txt").write_text("Nested license\n")
            (source / "main.go").write_text("Must not be copied\n")
            (source / "license-helper.go").write_text("// not normally a notice\n")
            self.assertEqual(LICENSES.copy_notices(source, target), 7)
            for name in ("LICENSE", "LICENSE-GO", "Licence.txt", "COPYING.md", "NOTICE", "AUTHORS"):
                self.assertEqual((target / name).read_bytes(), (source / name).read_bytes())
            self.assertEqual((target / "LICENSES/dependency.txt").read_text(), "Nested license\n")
            self.assertFalse((target / "main.go").exists())
            self.assertFalse((target / "license-helper.go").exists())

    def test_read_only_module_notice_directories_are_removable(self):
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "source"
            target = Path(directory) / "target"
            (source / "licenses").mkdir(parents=True)
            (source / "licenses/nested.txt").write_text("Original notice\n")
            (source / "licenses").chmod(0o555)
            try:
                LICENSES.copy_notices(source, target)
                self.assertEqual((target / "licenses").stat().st_mode & 0o777, 0o755)
            finally:
                (source / "licenses").chmod(0o755)

    def test_missing_npm_license_requires_exact_reviewed_exception(self):
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "source"
            source.mkdir()
            manifest = {"name": "lodash-unified", "version": "1.0.3",
                        "license": "MIT", "author": "Jack Works"}
            (source / "package.json").write_text(json.dumps(manifest))
            target = Path(directory) / "target"
            LICENSES.copy_web_notices(source, target)
            text = (target / "LICENSE.txt").read_text()
            self.assertIn("Jack Works", text)
            self.assertIn("Permission is hereby granted", text)
            self.assertNotIn("mico-v", text)
            self.assertEqual((source / "package.json").read_bytes(), (target / "package.json").read_bytes())
            for field in ("name", "version", "license", "author"):
                changed = dict(manifest, **{field: "unexpected"})
                (source / "package.json").write_text(json.dumps(changed))
                with self.assertRaises(ValueError):
                    LICENSES.copy_web_notices(source, Path(directory) / field)

    def test_toolchain_license_is_required_and_distribution_path_is_supported(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            goroot, relocated = root / "goroot", root / "relocated"
            goroot.mkdir()
            relocated.mkdir()
            with self.assertRaises(ValueError):
                LICENSES.copy_toolchain_notices(goroot, root / "missing", relocated)
            (relocated / "LICENSE").write_text("Distribution Go license\n")
            LICENSES.copy_toolchain_notices(goroot, root / "distribution", relocated)
            self.assertEqual((root / "distribution/LICENSE").read_text(), "Distribution Go license\n")
            (goroot / "LICENSE").write_text("Official Go license\n")
            LICENSES.copy_toolchain_notices(goroot, root / "official", relocated)
            self.assertEqual((root / "official/LICENSE").read_text(), "Official Go license\n")

    def test_invalid_version_does_not_create_output(self):
        with tempfile.TemporaryDirectory() as directory:
            target = Path(directory) / "output"
            result = subprocess.run(
                ["bash", str(ROOT / "scripts/package-release.sh"), "v1.2.3/../oops", str(target)],
                capture_output=True,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse(target.exists())

    def test_existing_output_is_never_overwritten(self):
        with tempfile.TemporaryDirectory() as directory:
            target = Path(directory)
            (target / "SHA256SUMS").write_text("existing release\n")
            result = subprocess.run(
                ["bash", str(ROOT / "scripts/package-release.sh"), "v1.2.3", directory],
                capture_output=True,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual((target / "SHA256SUMS").read_text(), "existing release\n")


if __name__ == "__main__":
    unittest.main()
