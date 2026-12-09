#!/usr/bin/env bash
# Compiles LighticaQuickAddCore.swift for macOS and runs it against a stub
# URLProtocol: request shape, defaults, and error mapping. The App Intents file
# needs the iOS SDK and is covered by the app build instead. macOS + Xcode only.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cp "$here/LighticaQuickAddCore.swift" "$work/Core.swift"
cp "$here/QuickAddCoreTests.swift" "$work/main.swift"
xcrun swiftc -parse-as-library -o "$work/tests" "$work/Core.swift" "$work/main.swift"
"$work/tests"
