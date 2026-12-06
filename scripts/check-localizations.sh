#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

if [ "$#" -eq 0 ]; then
  if output=$(NO_COLOR=1 TERM=dumb go tool mygo i18n check 2>&1); then
    printf '%s\n' "$output"
  else
    printf '%s\n' "$output" >&2
    exit 1
  fi
  # v0.11.1 warns but exits successfully for omitted translations or arguments.
  if printf '%s\n' "$output" | grep -Eq '^[[:space:]]*(▲|!)[[:space:]]'; then
    echo 'The localization catalogs have warnings.' >&2
    exit 1
  fi
  exit 0
fi

for app in "$@"; do
  plist="$app/Contents/Info.plist"
  plutil -lint "$plist"
  test "$(plutil -extract CFBundleDevelopmentRegion raw "$plist")" = zh-Hans
  test "$(plutil -extract CFBundleLocalizations raw "$plist")" = 2
  test "$(plutil -extract CFBundleLocalizations.0 raw "$plist")" = zh-Hans
  test "$(plutil -extract CFBundleLocalizations.1 raw "$plist")" = en
  for lang in zh-Hans en; do
    resource="$app/Contents/Resources/$lang.lproj/InfoPlist.strings"
    plutil -lint "$resource"
    for key in NSMicrophoneUsageDescription NSAudioCaptureUsageDescription; do
      expected=$(plutil -extract "$key" raw "resources/darwin/$lang.lproj/InfoPlist.strings")
      actual=$(plutil -extract "$key" raw "$resource")
      test -n "$expected"
      test "$actual" = "$expected"
    done
  done
done
