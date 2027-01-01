#!/usr/bin/env bash
# Copyright (c) Hoopoe Labs
# SPDX-License-Identifier: MPL-2.0

# Check that source files keep an existing MPL copyright notice.
# This does not rewrite holders or years. Inherited IBM, HashiCorp, and
# OpenTofu notices are accepted as-is, and new Hoopoe Labs files may carry
# the Hoopoe Labs notice.

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

fail=0

is_generated() {
  head -n 5 "$1" | grep -Eq 'Code generated .* DO NOT EDIT'
}

is_ignored() {
  case "$1" in
    ./hclsyntax/fuzz/testdata/*|./hclwrite/fuzz/testdata/*|./json/fuzz/testdata/*|./specsuite/tests/*)
      return 0
      ;;
  esac
  return 1
}

has_allowed_copyright() {
  head -n 8 "$1" | grep -Eq 'Copyright IBM Corp\.|Copyright \(c\) HashiCorp, Inc\.|Copyright \(c\) The OpenTofu Authors|Copyright \(c\) Hoopoe Labs'
}

has_mpl_spdx() {
  head -n 8 "$1" | grep -q 'SPDX-License-Identifier: MPL-2.0'
}

while IFS= read -r file; do
  if is_ignored "$file"; then
    continue
  fi
  if is_generated "$file"; then
    continue
  fi
  if ! has_allowed_copyright "$file" || ! has_mpl_spdx "$file"; then
    echo >&2 "ERROR: $file is missing a preserved MPL copyright notice."
    echo >&2 "Keep the existing IBM, HashiCorp, or OpenTofu notice, or use Copyright (c) Hoopoe Labs on new files."
    fail=1
  fi
done < <(find . -type f -name '*.go' -not -path './.git/*' | sort)

if ! grep -q 'Mozilla Public License, version 2.0' LICENSE; then
  echo >&2 "ERROR: LICENSE is missing the Mozilla Public License notice."
  fail=1
fi

if ! grep -q 'Copyright IBM Corp\.' LICENSE; then
  echo >&2 "ERROR: LICENSE is missing the inherited IBM copyright notice."
  fail=1
fi

if [[ "$fail" -ne 0 ]]; then
  exit 1
fi

echo "Copyright notices are present and preserved."
