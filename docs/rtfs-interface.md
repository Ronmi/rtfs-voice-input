# rtfs 與 rtfs-voice-input 之間的介面

rtfs 只透過兩支指令使用本專案：`listen`（錄音並辨識）與 `status`（查詢能不能用）。這份文件只寫約定，也就是 rtfs 那邊要照著寫的東西；為什麼這樣設計記在 `INTENT.md`（「rtfs 與本專案之間的介面」「VAD 由 daemon 負責」「rtfs 提供 intent」）。

rtfs 不直接連 daemon，也不需要知道用的是哪個後端。後端、模型、daemon 的位址都是本專案的設定。

## 相容原則

- 介面只會**加**參數、事件與欄位，不改、不刪現有的。
- rtfs 要忽略不認得的事件與欄位。
- 改動這份約定時要同時更新這份文件。rtfs 從這份文件的 git 紀錄得知改動（不在本專案記 rtfs 的待辦，理由見 `INTENT.md`「rtfs 那一側」）。

## 共通

- **失敗**：exit ≠ 0，stderr 的最後一行是給人看的中文（開頭是 `rtfs-voice-input: `），可以直接顯示給使用者。
- **stderr 平常也可能有字**：例如收到不認得的 stdin 指令時會寫一行警告。只有 exit ≠ 0 時才顯示 stderr。
- **stdout 只放 JSON**：一行一個物件，用 `SplitParser` 加 `JSON.parse` 逐行讀。
- **參數**（`listen`、`status` 都適用）：一般不用傳。`--uri` 由本專案的設定檔決定，rtfs 不要傳。

## `rtfs-voice-input status`

查詢語音功能現在能不能用，以及 daemon 的能力。只和 daemon 握手，不錄音、不會讓後端開始準備；本機一次約 5 ms。

```
$ rtfs-voice-input status
{"ok": true, "name": "rtfs-voice-input-ha", "vad": "always", "streaming": false}
{"ok": false, "error": "連不到語音辨識服務 tcp://127.0.0.1:10300，可能還沒啟用任何 daemon：…"}
```

| 欄位 | 什麼時候有 | 意思 |
|---|---|---|
| `ok` | 一定有 | `listen` 現在能不能用 |
| `error` | `ok` 為 false | 給人看的一行中文：連不上、版本不符（要重啟服務）等 |
| `name` | `ok` 為 true | daemon 的名稱，只供顯示 |
| `vad` | `ok` 為 true | daemon 會不會自己判斷講完，見下表 |
| `streaming` | `ok` 為 true | 講話時會不會送 `partial` |

| `vad` | 意思 | 對 rtfs 的影響 |
|---|---|---|
| `never` | 不會自己判斷講完 | 一定要 rtfs 寫 `stop` 才會結束；`listen --vad` 會失敗 |
| `optional` | 要求了才會 | 目前沒有這種 daemon；`listen --vad` 還不接受（要求的方式日後再定） |
| `always` | 一定會 | 可以用 `listen --vad`。**沒加 `--vad` 也可能在 rtfs 寫 `stop` 之前結束** |

- **連不上不算失敗**：一樣 exit 0，以 `ok: false` 表示。exit ≠ 0 只會是參數錯誤之類的問題。
- **只代表 daemon 能用**：後端的問題（HA 離線、Gemini 額度用完）要到 `listen` 才會知道。
- **要在背景執行**：daemon 在遠端（例如 homelab）又連不上時，最久約 8 秒才回來。不能擋住 UI，也不能等它回來才開始錄音。
- **什麼時候查**：啟動時、打開設定時、`listen` 失敗後各查一次就好，不要定時輪詢。

## `rtfs-voice-input listen`

開始錄音，講完後輸出辨識結果，然後結束。每講一句話跑一次。

```
rtfs-voice-input listen [--intent launcher] [--language zh-TW] [--vad]
```

### 參數

| 參數 | 意思 |
|---|---|
| `--intent` | 使用者現在在做什麼。launcher 開著時傳 `launcher`，其他情況不傳（用預設）。是開放的字串，不認得的會當成預設；目前還沒有後端會用它，先傳不影響結果 |
| `--language` | 使用者主要說的語言，BCP-47 代碼（例如 `zh-TW`、`en-US`），由各後端自己轉換，也用來挑 prompt 與後處理。只傳一個；夾雜英文之類由後端處理，不用寫進代碼。不傳時用各後端與 `config.yaml` 的預設（作者的設定是台灣華語） |
| `--vad` | 由 daemon 判斷講完就自動停止。只有 `status` 的 `vad` 是 `always` 時才能用，否則 `listen` 一啟動就失敗 |

### stdin

一行一個指令：

| 指令 | 意思 |
|---|---|
| `stop` | 停止錄音，開始辨識 |
| `cancel` | 丟掉這次錄音，直接結束（辨識中也可以） |
| 關閉 stdin（EOF） | 錄音中視同 `cancel`；已經 `stop` 之後就只是繼續等結果 |

### stdout 事件

照出現的順序：

| 事件 | 意思 |
|---|---|
| `{"event": "recording", "autostop": false}` | 真的開始收音了（啟動後約 0.2 秒），收到這個才顯示「錄音中」。`autostop` 為 true 表示這次可能不等 `stop` 就結束（daemon 判斷講完），有沒有 `--vad` 都一樣 |
| `{"event": "partial", "text": "打開"}` | 只有串流後端會送（`status` 的 `streaming` 為 true），可能有很多個。每次是到目前為止的完整文字，取代上一次。可以忽略，也可以即時顯示 |
| `{"event": "transcribing"}` | 錄音結束，等辨識結果。daemon 自己判斷講完、直接給結果時會**跳過**這個事件 |
| `{"event": "done", "id": "20261126-153012-ab12", "text": "打開 Teams"}` | 最終結果，之後程序就結束。`id` 留給日後的 `feedback` 用 |

### 結束

| 情況 | exit | stdout 的最後一個事件 |
|---|---|---|
| 正常辨識完 | 0 | `done` |
| 取消（`cancel`、錄音中 EOF、SIGTERM） | 0 | 沒有 `done` |
| 失敗（連不上 daemon、`--vad` 不支援、後端出錯、錄音失敗、等結果超過 60 秒） | ≠ 0 | 沒有 `done`，原因在 stderr |

### rtfs 要注意的

- **`done` 的 `text` 可能是空字串**（沒聽到話），這時不送出文字。反過來，沒講話時結果也常常不是空的（Whisper 會幻想出「謝謝觀看」、Gemini 可能只回「。」），本專案不處理。
- **`partial` 與 `done` 的 `text` 已經過後處理**（依使用者的設定，例如簡轉繁、自訂替換表，見 `docs/postprocess.md`），rtfs 不用自己轉。後處理失敗時是原文，不會因此失敗。
- **同時只能有一個 `listen`**：上一個還沒結束（還沒收到 `done`，或程序還沒退出）就不要再啟動。
- **程序可能在 rtfs 寫 `stop` 之前就結束**：daemon 自己判斷講完，或出錯。rtfs 寫 `stop` 時程序可能已經不在，寫入要能安全失敗。
- **shell 當掉或 reload**：stdin 會自動關閉，錄音跟著停止，麥克風不會一直開著。rtfs 不用另外處理。

## 不屬於介面的

- `rtfs-voice-input transcribe FILE`：測試用，拿現成的 wav 測後端。
- `rtfs-voice-input daemon …`：由 systemd user unit 啟動，rtfs 不用管。

## 之後會加的（還沒有）

- `rtfs-voice-input feedback ID TEXT`：回報使用者最後實際送出的文字（例如在 launcher 搜尋框改過的），讓訓練資料有正確答案。
- 錄音中的更多資訊：這次是怎麼結束的（`stop` 或 daemon 判斷講完）、有沒有開始說話。
- `vad` 為 `optional` 的 daemon 要怎麼要求它開 VAD。
