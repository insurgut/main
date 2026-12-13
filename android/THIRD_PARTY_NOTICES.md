# MAIN Android 0.3.11

The Android client in this directory is distributed under GPL-3.0-or-later.
The license text is in [LICENSE](LICENSE). The Go service is a separate program
and does not include these components.

The chat-list, conversation and composer UI include original code from
[Pingogram by Kyra Labs and contributors](https://github.com/kyra-labs/pingogram-android/tree/5fdc6dfc8d19a695564015ca6982ab583ab5fc3b),
distributed under GPL-3.0-or-later. MAIN changes dated 2026-12-13 replace the
Telegram data and event bindings with MAIN's own and remove unsupported
Telegram-specific slots. No affiliation with Pingogram or Telegram is implied.

The copies under `dev/kyralabs/pingogram` retain the original package names.
`PingogramComponents.kt` identifies the individual upstream functions it
contains. The MAIN bindings are in `PingogramAdapters.kt`, `MainActivity.kt`,
`Chat.kt` and `Components.kt`. `PingogramMessageMenuLayout.kt` contains the
upstream floating menu positioning algorithm.
The folder bar, its tab group, menu, chips, count animation and the tab
scroll implementation are also from the pinned Pingogram revision. Their
state and edit actions are connected to MAIN's personal folders API.

The original Google Sans Flex font is fetched by the build at the pinned
upstream commit and verified by SHA-256. It is under the SIL Open Font
License 1.1. Material Symbols vector assets are under Apache License 2.0.
Both notices are included in app assets.
