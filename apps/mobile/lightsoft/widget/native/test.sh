#!/usr/bin/env bash
# Run against the built .app. A control can appear in the gallery even when
# the app is missing the intent required to handle the tap.
set -euo pipefail
app="${1:?Pass the path to the built Lightica.app}"
widget="$app/PlugIns/LighticaWidget.appex"

for bundle in "$app" "$widget"; do
  metadata="$bundle/Metadata.appintents/extract.actionsdata"
  if [[ "$(plutil -extract actions.LighticaControlIntent.openAppWhenRun raw "$metadata")" != true ]]; then
    echo "Missing foreground LighticaControlIntent in $(basename "$bundle")" >&2
    exit 1
  fi
done

scheme="$(plutil -extract LighticaAppURLScheme raw "$widget/Info.plist")"
if [[ "$scheme" != "$(plutil -extract CFBundleIdentifier raw "$app/Info.plist")" ]]; then
  echo "The widget and control use different URL schemes" >&2
  exit 1
fi
echo "Both targets declare the foreground intent and use the same URL scheme."
