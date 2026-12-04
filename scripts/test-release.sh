#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
for script in release-common.sh package-release.sh test-release.sh; do
	bash -n "$ROOT/scripts/$script"
done
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s "$ROOT/tests/release" -p 'test_*.py' -v
