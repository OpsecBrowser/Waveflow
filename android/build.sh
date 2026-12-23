#!/bin/sh
# Builds the WaveFlow APK ("Upload Planner.apk" in OUT_DIR) without the Android SDK.
# Optional: ProGuard 7.6.1 (+ proguard-core, log4j, kotlin-stdlib) in TOOLS_DIR shrinks the dex.
# Needs: javac, zxing core 3.3.3, android-all jar (org.robolectric:android-all, compile only), dalvik-dx 16.0.1 and apksig 2.3.0 from Maven Central.
# usage: build.sh TOOLS_DIR OUT_DIR VERSION_CODE [VERSION_NAME]
set -e
# The signing key (release.p12) and its password (key.env: WF_KEY_PASS=...) stay out of the repo.
T=$1; O=$2; V=$3; VN=${4:-$3.0}; D=$(cd "$(dirname "$0")" && pwd)
rm -rf "$O/cls" "$O/app.jar" && mkdir -p "$O/cls" "$O/sign"
javac --release 8 -g:none -nowarn -cp "$T/android-all-14-robolectric-10818077.jar:$T/core-3.3.3.jar" -d "$O/cls" $(find "$D/src" -name '*.java')
IN="$O/cls $T/core-3.3.3.jar"
if [ -f "$T/proguard-base-7.6.1.jar" ]; then
  JH=$(dirname "$(dirname "$(readlink -f "$(which java)")")")
  java -cp "$(ls "$T"/proguard*.jar "$T"/log4j*.jar "$T"/kotlin-stdlib*.jar | tr '\n' ':')" proguard.ProGuard @"$D/proguard.pro" -injars "$O/cls" -injars "$T/core-3.3.3.jar" -outjars "$O/app.jar" \
    -libraryjars "$T/android-all-14-robolectric-10818077.jar" -libraryjars "$JH/jmods/java.base.jmod(!**.jar;!module-info.class)" >/dev/null
  rm -f "$O/app.jar.tmp"; IN="$O/app.jar"
fi
java -cp "$T/dalvik-dx-16.0.1.jar" com.android.dx.command.Main --dex --no-locals --min-sdk-version=26 --output="$O/classes.dex" $IN
rm -rf "$O/assets" && mkdir -p "$O/assets/web" && cp -r "$D/../web/." "$O/assets/web/" && rm -f "$O/assets/web/sw.js" && cp "$D/login.html" "$O/assets/web/login.html"
python3 "$D/mkapk.py" "$O/classes.dex" "$D/../web/icon-192.png" "$D/ic_stat.png" "$O/unsigned.apk" "$V" "$VN" "$O/assets"
javac -nowarn -cp "$T/apksig-2.3.0.jar" -d "$O/sign" "$D/Sign.java"
[ -z "$WF_KEY_PASS" ] && . "$D/key.env"; export WF_KEY_PASS
java --add-exports java.base/sun.security.x509=ALL-UNNAMED --add-exports java.base/sun.security.pkcs=ALL-UNNAMED --add-exports java.base/sun.security.util=ALL-UNNAMED \
  -cp "$T/apksig-2.3.0.jar:$O/sign" Sign "$D/release.p12" "$O/unsigned.apk" "$O/Upload Planner.apk"
