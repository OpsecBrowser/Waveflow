#!/bin/sh
# Builds everything for a release into dist/ and refreshes the iPhone web app in docs/app.
# usage: release.sh ANDROID_TOOLS_DIR VERSION_CODE VERSION_NAME "What changed"
# Bump `version` in main.go and APPVER in web/index.html first. See android/build.sh for the Android tools.
set -e
cd "$(dirname "$0")"
T=$1; CODE=$2; NAME=$3; NOTES=$4; W=$(mktemp -d)
grep -q "const version = $CODE\$" main.go && grep -q "APPVER='$NAME'" web/index.html || { echo "The versions in main.go and web/index.html don't match $CODE / $NAME"; exit 1; }
rm -rf dist docs/app && mkdir -p dist
cp -r web docs/app
sed -i "s/waveflow-v[0-9a-z.]*/waveflow-v$CODE/" docs/app/sw.js
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H=windowsgui" -o dist/WaveFlow.exe .
makensis -V2 -DVERSION="$NAME" -DEXE="$PWD/dist/WaveFlow.exe" -DOUT="$PWD/dist/WaveFlow-Setup.exe" installer/waveflow.nsi
sh android/build.sh "$T" "$W" "$CODE" "$NAME"
cp "$W/Upload Planner.apk" dist/WaveFlow.apk
CODE=$CODE NAME=$NAME NOTES=$NOTES python3 - <<'PY'
import hashlib, json, os
sha = lambda f: hashlib.sha256(open('dist/' + f, 'rb').read()).hexdigest()
json.dump({'code': int(os.environ['CODE']), 'name': os.environ['NAME'], 'notes': os.environ['NOTES'],
           'sha256': sha('WaveFlow.apk'), 'winSha256': sha('WaveFlow-Setup.exe')}, open('dist/version.json', 'w'), indent=1)
PY
rm -rf "$W"; ls -l dist
