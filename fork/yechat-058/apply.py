from pathlib import Path
from shutil import copyfile

sources = Path(__file__).resolve().parent
base = Path("app/src")
main = base / "main/kotlin/dev/kyralabs/pingogram/navigation"
test = base / "test/kotlin/dev/kyralabs/pingogram/navigation"
page = main / "UsernameAppearance.kt"
s = page.read_text()
for name in ("FieldGroup", "FieldMessage", "ProfileTextField"):
    s = s.replace(f"import dev.kyralabs.pingogram.feature.settings.ui.{name}\n", "")
def edit(before, after):
    global s
    assert s.count(before) == 1, before
    s = s.replace(before, after)

edit("var custom by remember { mutableStateOf(List(3) { person.usernameColors.getOrNull(it).orEmpty() }) }",
     "var custom by remember { mutableStateOf(person.usernameColors.take(3).filter(hexColor::matches)) }")
edit("val validCustom = custom.filter(String::isNotEmpty).all(hexColor::matches)",
     "val validCustom = custom.size in 1..3 && custom.all(hexColor::matches)")
edit("val palettes = if (choices?.custom == true) listOf(preview) else choices?.palettes.orEmpty()",
     """val palettes = if (choices?.custom == true) emptyList() else choices?.palettes.orEmpty()
                    if (choices?.custom == true) {
                        UsernameCustomPalette(custom, enabled = !busy) { custom = it }
                    }""")
edit("if (palettes.isNotEmpty()) {", "if (choices?.custom != true && palettes.isNotEmpty()) {")
edit('''                    } else {
                        Text(
                            if (busy) "Загружаю палитры…" else "Нет доступных палитр"''',
     '''                    } else if (choices?.custom != true) {
                        Text(
                            if (busy) "Загружаю палитры…" else "Нет доступных палитр"''')
begin = s.index('        if (choices?.custom == true) FieldGroup(')
end = s.index('        if (choices?.portrait == true', begin)
s = s[:begin] + s[end:]
page.write_text(s)
copyfile(sources / "UsernameColorWheel.kt", main / "UsernameColorWheel.kt")
copyfile(sources / "UsernameColorWheelTest.kt", test / "UsernameColorWheelTest.kt")
