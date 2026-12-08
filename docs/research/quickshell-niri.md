# 查證：QuickShell 的 Process 與 niri 的按鍵綁定

設計 `listen` 介面時查的外部事實（2026-11-26）。用到這些事實的決定在 `INTENT.md` 的「rtfs 與本專案之間的介面」。

- **QuickShell 0.3.2 的 `Process`**（看 `quickshell-io.qmltypes` 與 rtfs 現有程式）：`write()` 寫 stdin（`Privacy.qml`、`Osk.qml`、`AutoLock.qml` 都在用）；把 `stdinEnabled` 設成 `false` 會關閉 stdin（`Config.qml` 在用）；`signal(int)` 存在但 rtfs 沒用過。
- **QuickShell 的 `Socket`** 斷線後不會自己重連，`Niri.qml` 得自己重試。
