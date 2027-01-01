# The Bills app for Android

A thin shell around the server's pages (see `docs/adr/0002`). It does three things:

- asks once for the server's address, keeps it on the phone, and shows the pages in a WebView;
- fetches `GET /api/reminders` each time the app is opened, after each page, and every 6 hours in
  the background, and keeps one alarm set per Reminder;
- shows each Reminder by itself, whether or not the server is up, and sets the alarms again after
  a restart or an app update.

An answer that is not a good one changes nothing, so the phone keeps the Reminders it has.

## Build and test

Needs JDK 17, and the Android SDK (platform 34, build-tools 34.0.0) at `$ANDROID_HOME`.

```sh
cd android
./gradlew testDebugUnitTest lintDebug assembleDebug
```

The APK is `app/build/outputs/apk/debug/app-debug.apk`.

## Install

```sh
adb install -r app/build/outputs/apk/debug/app-debug.apk
```

Or copy the APK to the phone and open it there. An update only installs over a build signed with
the same key; a debug build is signed with `~/.android/debug.keystore` of the machine that made it.

## Debug and release

| | Debug | Release |
|---|---|---|
| `http://` addresses | allowed, for the home network | refused |
| "Test Reminder in 1 minute" | hold the app's icon | not there |

To check Reminders on a phone: sign in once and allow notifications, stop the server, hold the
app's icon, tap the test Reminder, and leave the app closed for a minute.

To point the app at another server while the first one is still up, clear the app's storage in the
phone's settings. When the first one is down, the app offers it by itself.
