"""Remove upstream visual identity from the applied yeчат Android source tree."""
from base64 import b64decode
from pathlib import Path
import re
import subprocess
import sys
import xml.etree.ElementTree as ET

ROOT = Path.cwd()
UI = "core/ui/src/main/kotlin/dev/kyralabs/pingogram/core/ui/illustration/Illustrations.kt"
AUTH = "feature/auth/src/main/kotlin/dev/kyralabs/pingogram/feature/auth/ui/WelcomeScreen.kt"
ART = Path("art")
A = "{http://schemas.android.com/apk/res/android}"
OLD_DRAWABLE = "ic_" + "pingogram"
OLD_WORDMARK = "pingogram_" + "wordmark"
OLD_ANIMATION = "anim-" + "dart"
LOGOS = ["art/logo_full.svg", "art/logo_full_mono.svg", "art/logo_mark.svg",
         "art/logo_mark_mono.svg", "art/ic_notification.svg", "docs/images/logo_full_dark.svg"]
STORE = Path("fastlane/metadata/android/en-US/images")
GENERATED = [ART / "feature_graphic.png", STORE / "featureGraphic.png", STORE / "icon.png"]

STORE_RASTERS = {
    "feature_graphic.png": (
        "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"
        "gg=="
    ),
    "store_icon.png": (
        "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"
    ),
}

def edit(file, change):
    file = Path(file)
    old = file.read_text(encoding="utf-8")
    new = change(old)
    assert new != old, f"Expected replacement in {file}"
    file.write_text(new, encoding="utf-8")

def version_asset():
    return ET.parse("app/src/main/res/drawable/yechat_brand_mark.xml").find(".//path").attrib[A + "pathData"]

def verify():
    canonical = version_asset()
    for path in [
        "app/src/main/res/drawable/ic_launcher_foreground.xml",
        "app/src/main/res/drawable/ic_launcher_monochrome.xml",
        "core/ui/src/main/res/drawable/ic_yechat_mark.xml",
        "core/notifications/src/main/res/drawable/ic_yechat_notification.xml",
    ]:
        tree = ET.parse(path)
        assert [x.get(A + "pathData") for x in tree.findall(".//path")] == [canonical], path
    launcher = [*Path("app/src").glob("*/res/drawable*/ic_launcher_foreground.xml")]
    assert launcher == [Path("app/src/main/res/drawable/ic_launcher_foreground.xml")], launcher
    for p in [*LOGOS, *Path(".").glob(f"**/res/**/{OLD_DRAWABLE}.xml"),
              *Path(".").glob(f"**/res/**/{OLD_WORDMARK}.xml")]:
        assert not Path(p).exists(), p
    for p in [*ART.glob("illustrations/*.svg"), ART / "illustrations/motion-spec.json", Path(UI)]:
        assert OLD_ANIMATION not in p.read_text(), p
    assert len(list(ART.glob("illustrations/*.svg"))) == 49
    assert Path(UI).read_text().count('name = "anim-yechat/body"') == 15
    for p in GENERATED:
        assert p.read_bytes()[:8] == b"\x89PNG\r\n\x1a\n", p
    for f in ROOT.glob("**/src/**/*"):
        if f.suffix not in (".kt", ".java", ".xml") or not f.is_file():
            continue
        src = f.read_text(encoding="utf-8")
        assert not re.search(rf"\b({OLD_DRAWABLE}|{OLD_WORDMARK})\b", src), f
        if f.suffix == ".xml":
            assert not re.search(r"M(?:69\.9174|21\.8297|19\.4656)\b", src), f
    print("yeчат branding: 15 animated scenes, launcher and Monet, profile QR, widgets, store and notifications checked")

def nonzero_mark(mark):
    # The canonical Android vector uses evenOdd. Illustrations use non-zero winding:
    # reverse the two letter outlines without changing the enclosing silhouette.
    pieces = re.findall(r"M[^M]+", mark)
    assert len(pieces) == 4
    result = [pieces[0]]
    for piece in pieces[1:3]:
        segments, point = [], None
        for command, args in re.findall(r"([MLHVCZ])([^MLHVCZ]*)", piece):
            values = tuple(map(float, re.findall(r"-?\d+(?:\.\d+)?", args)))
            if command == "M":
                point = values
            elif command in "LHVC":
                end = {"L": lambda: values, "H": lambda: (values[0], point[1]),
                       "V": lambda: (point[0], values[0]), "C": lambda: values[4:]}[command]()
                reverse = ("C", values[2:4] + values[:2] + point) if command == "C" else ("L", point)
                segments.append(reverse)
                point = end
        assert point and segments
        commands = [("M", point), *reversed(segments)]
        result.append(" ".join(c + " ".join(f"{n:g}" for n in v) for c, v in commands) + " Z")
    return " ".join([*result, pieces[3]])

def scale_mark(mark, cx, cy, width):
    # The canonical mark uses only absolute M/L/H/V/C/Z and explicit coordinates.
    scale = width / 1002
    tokens = re.findall(r"[A-Za-z]|-?\d+(?:\.\d+)?", mark)
    data = []
    cmd = None
    for t in tokens:
        if t.isalpha():
            assert t in "MLHVCZ", t
            cmd, i = t, 0
            data.append(t)
        else:
            is_y = cmd == "V" or (cmd != "H" and i % 2 == 1)
            offset, center = (cy, 642.5) if is_y else (cx, 626)
            data.append(f"{offset + (float(t) - center) * scale:.3f}".rstrip("0").rstrip("."))
            i += 1
    return " ".join(data)

def welcome(src):
    for item in ["foundation.layout.aspectRatio", "foundation.layout.widthIn", "material3.Icon",
                 "ui.res.painterResource", "ui.semantics.contentDescription"]:
        src = src.replace(f"import androidx.compose.{item}\n", "")
    src = src.replace("import dev.kyralabs.pingogram.core.ui.theme.sizes\n", "")
    i = src.index("/**\n * Pingogram's wordmark")
    j = src.index("/**\n * \"Start messaging\"", i)
    src = src[:i] + """@Composable
private fun Wordmark() {
    Text(
        text = stringResource(R.string.auth_welcome_title),
        style = MaterialTheme.typography.displaySmall,
        color = MaterialTheme.colorScheme.onSurface,
        textAlign = TextAlign.Center,
        modifier = Modifier.fillMaxWidth().semantics { heading() },
    )
}

""" + src[j:]
    return re.sub(r"private const val WORDMARK_WIDTH_FRACTION[^\n]*\n\n/\*\*[^\n]*\n"
                  r"private const val WORDMARK_ASPECT_RATIO[^\n]*\n\n", "", src)

def apply():
    mark = version_asset()
    # The debug source set has higher merge priority. Its old gradient vector
    # overrides BOTH the adaptive launcher foreground and the splash icon.
    Path("app/src/debug/res/drawable/ic_launcher_foreground.xml").unlink(missing_ok=True)
    Path("core/ui/src/main/res/drawable/ic_yechat_mark.xml").write_text(
        Path("app/src/main/res/drawable/yechat_brand_mark.xml").read_text()
        .replace('android:width="48dp"', 'android:width="24dp"')
        .replace('android:height="48dp"', 'android:height="24dp"')
        .replace("#C3C5C5", "#FFFFFFFF")
    )
    for f in Path(".").glob("**/src/**/*.kt"):
        if f.is_file() and f"{OLD_DRAWABLE}" in f.read_text(encoding="utf-8"):
            edit(f, lambda s: s.replace(f"R.drawable.{OLD_DRAWABLE}", "R.drawable.ic_yechat_mark"))
    edit(AUTH, welcome)
    for p in [*LOGOS, f"core/ui/src/main/res/drawable/{OLD_DRAWABLE}.xml",
              f"feature/auth/src/main/res/drawable/{OLD_WORDMARK}.xml"]:
        Path(p).unlink()
    widths = {1:34, 2:27, 4:24, 5:31, 6:32, 7:30, 8:29, 9:48, 10:34, 11:35, 13:30, 16:35, 17:30, 36:24}
    changed = []
    for p in sorted(ART.glob("illustrations/*.svg")):
        s = p.read_text()
        g = re.search(rf'id="{OLD_ANIMATION}" data-pivot="([\d.]+),([\d.]+)"', s)
        if not g:
            continue
        changed.append(p.name)
        n = int(re.search(r"-s(\d+)", p.stem)[1])
        new_path = scale_mark(nonzero_mark(mark), float(g[1]), float(g[2]), widths[n])
        # Preserve timing, geometry of other layers, and the original s16 clock hub.
        s, count = re.subn(rf'<path id="{OLD_ANIMATION}/body"[^\n]*/>',
                           f'<path id="anim-yechat/body" class="slot-primary" data-paint="fill" d="{new_path}"/>', s)
        assert count == 1, p
        p.write_text(s.replace(OLD_ANIMATION, "anim-yechat"))
    assert len(changed) == 15, changed
    edit(ART / "illustrations/motion-spec.json", lambda s: s.replace(OLD_ANIMATION, "anim-yechat"))
    edit(ART / "illustrations/README.txt", lambda s: s.replace(OLD_ANIMATION, "anim-yechat")
         .replace("The Pingogram mark (one path, anim-yechat/body; no crease).", "The yeчат mark (anim-yechat/body)."))
    subprocess.run([sys.executable, "tools/illustrations/generate.py"], check=True)

    # Replace the store rasters and stop documentation from redistributing the obsolete brand.
    for p, name in zip(GENERATED, ["feature_graphic.png", "feature_graphic.png", "store_icon.png"]):
        p.write_bytes(b64decode(STORE_RASTERS[name]))
    edit("README.md", lambda s: re.sub(r'<picture>\s*<source[^\n]*logo_full_dark[^\n]*\n[^\n]*logo_full[^\n]*\n</picture>',
        '<img src="art/yechat.svg" alt="yeчат" width="160">', s, count=1))
    edit("README.md", lambda s: re.sub(r'    <td[^\n]*>\s*<picture>\s*<source[^\n]*welcome-dark[^\n]*\n'
        r'[^\n]*welcome-light[^\n]*\n\s*</picture>\s*<br><sub>Welcome</sub>\s*</td>\n', '', s, count=1))
    edit("tools/stores/images.sh", lambda s: s.replace("art/logo_full.svg", "art/yechat.svg").replace("width:720px", "width:360px"))
    edit("tools/readme/screenshots.sh", lambda s: re.sub(r'^  "welcome-(?:light|dark)\|[^\n]*\n', "", s, flags=re.M))
    edit("docs/DESIGN_SYSTEM.md", lambda s: re.sub(
        r"- The owner's artwork lives in `art/`.*?(?=- App shortcuts)",
        "- yeчат artwork: `art/yechat.svg` and the matching launcher foreground, monochrome layer, UI mark and "
        "notification vector. The welcome heading uses localized text. In-app marks inherit the current colors.\n", s, flags=re.S))
    for p in Path("docs/screenshots").glob("welcome-*.png"):
        p.unlink()
    # These are generated screenshots of old, branded UI. Test sources remain in place.
    for glob in [
        "feature/auth/src/test/snapshots/*AuthScreenScreenshotTest.welcome.*.png",
        "feature/auth/src/test/snapshots/*AuthScreenScreenshotTest.qrCode.*.png",
        "feature/auth/src/test/snapshots/*AuthAdaptiveScreenshotTest.welcome*.png",
        "feature/auth/src/test/snapshots/*AuthAdaptiveScreenshotTest.qrCode*.png",
        "feature/settings/src/test/snapshots/*AboutScreenScreenshotTest.*.png",
        "feature/settings/src/test/snapshots/*SettingsPagesScreenshotTest.about*.png",
        "app/src/test/snapshots/*RecentChatsWidgetScreenshotTest.*.png",
        "app/src/test/snapshots/*ConversationWidgetScreenshotTest.*.png",
        "core/ui/src/test/snapshots/*IllustrationScreenshotTest.*.png",
    ]:
        for p in Path(".").glob(glob):
            p.unlink()
    verify()

if __name__ == "__main__":
    if sys.argv[1:] == ["--verify"]:
        verify()
    elif not sys.argv[1:]:
        apply()
    else:
        raise SystemExit("usage: rebrand.py [--verify]")
