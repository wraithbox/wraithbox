#!/bin/sh
# Build x33 and sign it ad hoc with spikes/vm.entitlements into <scratch>/x33.
# Usage: build.sh <scratch dir>
set -eu
here=$(cd "$(dirname "$0")" && pwd)
scratch=$(cd "$1" && pwd)
(cd "$here" && swift build -c release --scratch-path "$scratch/x33-build")
rm -f "$scratch/x33"
cp "$scratch/x33-build/release/x33" "$scratch/x33"
codesign -f -s - --entitlements "$here/../vm.entitlements" "$scratch/x33"
