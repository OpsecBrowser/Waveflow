# WaveFlow

An upload planner for people who post shorts and videos. It shows how many uploads are left today, tracks each one from idea to upload, and reminds you until they're done.

**[Website and downloads](https://opsecbrowser.github.io/waveflow/)**

![WaveFlow on a PC](docs/img/share.png)

| Device | Get it | Updates |
| --- | --- | --- |
| Windows | [WaveFlow-Setup.exe](https://github.com/OpsecBrowser/waveflow/releases/latest/download/WaveFlow-Setup.exe) | The app offers new versions and installs them |
| Android 8+ | [WaveFlow.apk](https://github.com/OpsecBrowser/waveflow/releases/latest/download/WaveFlow.apk) | The app offers new versions, you confirm the install |
| iPhone | [Web app](https://opsecbrowser.github.io/waveflow/app/): open in Safari, Share, Add to Home Screen | Updates itself |

The iPhone version runs by itself. Reminders and PC sync need the Android or Windows app.

## How it's built

- `main.go` and the other Go files: the Windows app. It serves the interface to its own WebView2 window and syncs phones over HTTPS with a pinned certificate.
- `web/`: the interface, shared by every version.
- `android/`: the Android app, built without the Android SDK (`android/build.sh`).
- `installer/`: the Windows setup, built with NSIS.
- `docs/`: the website, with the iPhone web app in `docs/app`.

Run it locally with `go run .`, then open http://127.0.0.1:8788.

`release.sh` builds every file for a release. You need your own Android signing key in `android/release.p12` with its password in `android/key.env`. For Google sign-in, put your own `google-client.json` next to the exe.
