#!/usr/bin/env bash
# Rewrites calls of the deleted db.Schema(ctx) as db.From(ctx).Schema(), in
# the Go files under the given directories, or the current one. It's safe
# to run again: rewritten calls no longer match.
set -euo pipefail
files=$(rg -l --type go 'db\.Schema\(' "${@:-.}" || true)
if [ -n "$files" ]; then
	echo "$files" | xargs perl -0pi -e 's/\bdb\.Schema(\((?:[^()]++|(?1))*\))/db.From$1.Schema()/g'
fi
