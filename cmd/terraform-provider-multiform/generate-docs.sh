#!/usr/bin/env bash
# Regenerates the registry docs into the repository-root docs/ (index.md and
# resources/ only). Needs tfplugindocs and a terraform-compatible binary named
# "terraform" in PATH; the multiform build works. tfplugindocs wipes its output
# directory, so it renders here and only the two registry paths are copied out.
set -euo pipefail
cd "$(dirname "$0")"
tfplugindocs generate --provider-name multiform --rendered-provider-name multiform --rendered-website-dir docs
mkdir -p ../../docs/resources
cp docs/index.md ../../docs/index.md
cp docs/resources/*.md ../../docs/resources/
rm -rf docs
