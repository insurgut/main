#!/usr/bin/env bash
set -euo pipefail
smoke=$(cd "$1"; pwd)
upstream=$(cd "$2"; pwd)
sdk="${ANDROID_HOME:?}"
export PATH="$sdk/platform-tools:$sdk/emulator:$sdk/cmdline-tools/latest/bin:$PATH"
export ANDROID_USER_HOME="$HOME/.android" ANDROID_EMULATOR_HOME="$HOME/.android" ANDROID_AVD_HOME="$HOME/.android/avd"
unset ANDROID_SDK_HOME
mkdir -p "$ANDROID_AVD_HOME"
test -c /dev/kvm
sudo chmod a+rw /dev/kvm
adb start-server
emu_log=$(mktemp)
image='system-images;android-36;google_apis;x86_64'
sdkmanager --install emulator platform-tools 'platforms;android-36' 'build-tools;35.0.0' "$image"
test -f "$sdk/system-images/android-36/google_apis/x86_64/system.img"
avd="$ANDROID_AVD_HOME/yechat-voice-044.avd"
avdmanager create avd --force --name yechat-voice-044 --package "$image" --device pixel_6 --path "$avd" <<< no || true
if [ ! -f "$ANDROID_AVD_HOME/yechat-voice-044.ini" ]; then
  if [ ! -f "$avd/config.ini" ]; then
    mkdir -p "$avd"
    cat > "$avd/config.ini" <<'CFG'
AvdId=yechat-voice-044
abi.type=x86_64
hw.cpu.arch=x86_64
hw.cpu.ncore=2
hw.ramSize=2048
hw.lcd.density=420
hw.lcd.width=1080
hw.lcd.height=2400
hw.keyboard=yes
hw.audioInput=yes
hw.audioOutput=yes
disk.dataPartition.size=2G
tag.id=google_apis
tag.display=Google APIs
image.sysdir.1=system-images/android-36/google_apis/x86_64/
CFG
  fi
  printf 'avd.ini.encoding=UTF-8\npath=%s\ntarget=android-36\n' "$avd" > "$ANDROID_AVD_HOME/yechat-voice-044.ini"
fi
emulator -list-avds
if ! command -v pulseaudio >/dev/null; then
    sudo apt-get update -qq
    sudo apt-get install -y -qq pulseaudio pulseaudio-utils
fi
pulseaudio --start --exit-idle-time=-1
pactl load-module module-null-sink sink_name=voice_test_input rate=48000
pactl load-module module-null-sink sink_name=voice_test_output rate=48000
pactl set-default-source voice_test_input.monitor
pactl set-default-sink voice_test_output
export QEMU_AUDIO_DRV=pa
python3 -u "$smoke/tone.py" | pacat --playback --device=voice_test_input --rate=48000 --channels=1 --format=s16le &
emulator -avd yechat-voice-044 -port 5554 -accel on -no-window -no-boot-anim -gpu swiftshader_indirect -no-snapshot -allow-host-audio -verbose > "$emu_log" 2>&1 &
emu=$!
cleanup() {
    local status=$?
    if [[ $status != 0 ]]; then
        tail -120 "$emu_log"
        adb devices -l || true
    fi
    kill "$emu" "${peer:-$emu}" 2>/dev/null || true
}
trap cleanup EXIT
w=$(mktemp -d)
sdkbt="$sdk/build-tools/35.0.0"
platform="$sdk/platforms/android-36/android.jar"
src="$upstream/core/tdlib/src/main/kotlin/dev/kyralabs/pingogram/core/tdlib/main"
mkdir -p "$w/dex"
cd "$w"
central=https://repo.maven.apache.org/maven2
get() {
  for mirror in https://maven-central.storage-download.googleapis.com/maven2 "$central" https://repo1.maven.org/maven2; do
    if curl --fail --retry 2 -sSL "$mirror/$2" -o "$1.jar"; then return 0; fi
  done
  return 1
}
get compiler org/jetbrains/kotlin/kotlin-compiler-embeddable/2.3.0/kotlin-compiler-embeddable-2.3.0.jar
get stdlib org/jetbrains/kotlin/kotlin-stdlib/2.3.0/kotlin-stdlib-2.3.0.jar
get script org/jetbrains/kotlin/kotlin-script-runtime/2.3.0/kotlin-script-runtime-2.3.0.jar
get daemon org/jetbrains/kotlin/kotlin-daemon-embeddable/2.3.0/kotlin-daemon-embeddable-2.3.0.jar
get reflect org/jetbrains/kotlin/kotlin-reflect/1.6.10/kotlin-reflect-1.6.10.jar
get kotlinx org/jetbrains/kotlinx/kotlinx-coroutines-core-jvm/1.8.0/kotlinx-coroutines-core-jvm-1.8.0.jar
get annotations org/jetbrains/annotations/13.0/annotations-13.0.jar
get okhttp com/squareup/okhttp3/okhttp/4.12.0/okhttp-4.12.0.jar
get okio com/squareup/okio/okio-jvm/3.6.0/okio-jvm-3.6.0.jar
mapfile -t engine < <(find "$src" -maxdepth 1 -type f \( -name 'YeChat*Audio*.kt' -o -name 'YeChatPcm*.kt' -o -name 'YeChatCallReconnect.kt' -o -name 'YeChatEchoGuard.kt' \) | sort)
java -cp 'compiler.jar:stdlib.jar:script.jar:daemon.jar:reflect.jar:kotlinx.jar:annotations.jar' org.jetbrains.kotlin.cli.jvm.K2JVMCompiler \
    -jvm-target 17 -no-reflect -no-stdlib -classpath "$platform:stdlib.jar:okhttp.jar:okio.jar:annotations.jar" \
    -d compiled.jar "${engine[@]}" "$smoke/NativeAudioSmoke.kt"
"$sdkbt/d8" --min-api 24 --lib "$platform" --output dex compiled.jar stdlib.jar okhttp.jar okio.jar
cat > AndroidManifest.xml <<'XML'
<manifest xmlns:android="http://schemas.android.com/apk/res/android" package="dev.lisurgut.yechat.voicesmoke" android:versionCode="1" android:versionName="1">
  <uses-sdk android:minSdkVersion="24" android:targetSdkVersion="35" />
  <uses-permission android:name="android.permission.RECORD_AUDIO" />
  <uses-permission android:name="android.permission.MODIFY_AUDIO_SETTINGS" />
  <uses-permission android:name="android.permission.INTERNET" />
  <application android:usesCleartextTraffic="true" android:debuggable="true" android:label="Voice smoke">
    <activity android:name="dev.kyralabs.pingogram.core.tdlib.main.NativeAudioSmoke" android:exported="true" />
  </application>
</manifest>
XML
"$sdkbt/aapt" package -f -M AndroidManifest.xml -I "$platform" -F smoke-unsigned.apk
(cd dex && zip -q -0 ../smoke-unsigned.apk classes*.dex)
keytool -genkeypair -noprompt -keystore test.jks -storepass android -keypass android -alias test -keyalg RSA -keysize 2048 -validity 30 -dname 'CN=Audio Test' > /dev/null 2>&1
"$sdkbt/zipalign" -f 4 smoke-unsigned.apk smoke-aligned.apk
"$sdkbt/apksigner" sign --ks test.jks --ks-pass pass:android --out smoke.apk smoke-aligned.apk
python3 -m venv venv
venv/bin/pip -q install 'cryptography==45.0.7' 'websockets==15.0.1'
venv/bin/python "$smoke/peer.py" > peer.log 2>&1 &
peer=$!
for _ in {1..90}; do
    kill -0 "$emu" || exit 1
    if adb devices | grep -q '^emulator-5554[[:space:]]\+device$'; then break; fi
    sleep 2
done
timeout 12 adb wait-for-device
timeout 160 bash -c 'until [[ $(adb shell getprop sys.boot_completed | tr -d "\r") == 1 ]]; do sleep 3; done'
adb install --no-incremental -g smoke.apk
adb shell pm list packages -U dev.lisurgut.yechat.voicesmoke
adb reboot
timeout 120 adb wait-for-device
timeout 180 bash -c 'until [[ $(adb shell getprop sys.boot_completed | tr -d "\r") == 1 ]]; do sleep 3; done'
adb shell pm list packages -U dev.lisurgut.yechat.voicesmoke
adb shell pm grant dev.lisurgut.yechat.voicesmoke android.permission.RECORD_AUDIO
adb shell dumpsys package dev.lisurgut.yechat.voicesmoke | grep -E "RECORD_AUDIO: granted=true"
adb shell input keyevent 82
adb reverse tcp:18891 tcp:18891
adb logcat -c
adb shell am start -W -n dev.lisurgut.yechat.voicesmoke/dev.kyralabs.pingogram.core.tdlib.main.NativeAudioSmoke
for _ in {1..35}; do
  adb logcat -d -s Audio044Smoke YeChatNativeAudio AudioTrack AudioRecord AudioFlinger AndroidRuntime > logcat.txt
  if grep -q PLAYER_READY logcat.txt && grep -q RECONNECT_TRUE logcat.txt && grep -q RECONNECT_FALSE logcat.txt && grep -q CAPTURE_RESUME_VALID peer.log; then
    cat logcat.txt peer.log
    exit 0
  fi
  if grep -qE 'FAILED|FATAL EXCEPTION' logcat.txt || grep -q NONCE_REPLAY peer.log; then break; fi
  sleep 1
done
cat logcat.txt peer.log
exit 1
