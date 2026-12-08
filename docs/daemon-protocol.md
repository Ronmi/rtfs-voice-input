# CLI 與 daemon 之間的協定

CLI（`rtfs-voice-input listen`／`transcribe`／`status`）和 daemon 之間講 [Wyoming](https://github.com/OHF-Voice/wyoming) 協定的子集，依據 1.12 的語意。這份文件寫的是約定，也就是寫一個新 daemon 時要照著做的東西；為什麼這樣設計記在 `INTENT.md`（「本專案的協定：Wyoming 子集」「VAD 由 daemon 負責」「rtfs 提供 intent」）。rtfs 那一側的約定在 `docs/rtfs-interface.md`。

## 相容原則

- 只採用下面列出的事件與欄位。Wyoming 日後改版，我們不一定跟。
- Wyoming 沒有的東西放在 `data` 的額外欄位（目前只有 `rtfs_vad`），不認得的一方要忽略。
- 雙方都要忽略不認得的事件與欄位。
- 要能接別人的 Wyoming server（例如 wyoming-faster-whisper），所以 CLI 不能依賴我們自己加的欄位：沒有時要有合理的退路（見「握手」）。
- 改動這份約定時要同時更新這份文件。

## 傳輸

- **只用 TCP**，位址寫成 `tcp://主機:埠`，預設 `tcp://127.0.0.1:10300`。daemon 可能在遠端（例如 homelab），不能假設是本機。
- daemon 是常駐服務：登入時由 systemd user unit 啟動，照 `--uri` 自己 bind，不用 socket activation。
- **一次辨識一條連線**：CLI 連上、握手、辨識一次，拿到結果就斷線。daemon 要能同時處理多條連線，也要允許同一條連線上做好幾次辨識（每次 `transcribe` 重新開始）。
- **斷線就是取消**：CLI 斷線（使用者 `cancel`、rtfs 關掉程序）時，daemon 要中止這次辨識和送往後端的請求，不必回任何東西。

## 訊息格式

每則訊息：

1. 一行 JSON header，以 `\n` 結尾：`{"type": ..., "version": "1.12.0", "data_length": N, "payload_length": M}`。
2. 接著 `data_length` bytes 的 JSON 物件（事件的 `data`）。
3. 再接 `payload_length` bytes 的二進位 payload（只有 `audio-chunk` 有）。

header 裡也可以直接帶 `data`，會和其後的 data 區段合併，後者優先。`wyoming/` 的 `Read`／`Write` 已經處理好這些。

## 握手

CLI 連上後先送 `describe`，等 `info`；途中收到別的事件就跳過。

| 方向 | 事件 | data |
|---|---|---|
| CLI → daemon | `describe` | 無 |
| daemon → CLI | `info` | `asr`：語音辨識程式的清單 |

`asr` 裡每個程式的欄位（照官方的 `AsrProgram`，官方 client 解析時需要這些欄位都在）：

| 欄位 | 要求 |
|---|---|
| `name` | 我們的 daemon 一律以 `rtfs-voice-input-` 開頭（例如 `rtfs-voice-input-ha`），CLI 靠這個認出是自己人 |
| `version` | 我們的 daemon 填執行檔的版本。CLI 遇到 `rtfs-voice-input` 開頭的程式會比對版本，不同就報錯、提示重啟服務（daemon 和 CLI 是同一個執行檔，版本不同代表升級後沒重啟） |
| `installed` | 要是 `true`，CLI 只看已安裝的程式 |
| `attribution`、`description`、`models` | 照官方格式填；`models` 的 `languages` 可以只列預設語言 |
| `supports_transcript_streaming` | 會送 `transcript-chunk` 就是 `true`（`status` 回報給 rtfs 的 `streaming`） |
| `requires_external_vad` | 只有 VAD 能力是 `always` 時才是 `false` |
| `rtfs_vad` | 我們自己加的：`never`／`optional`／`always`，見下表 |

- CLI 用**第一個**已安裝的程式（`transcribe` 不指定程式，server 用的就是它）。一個 daemon 只提供一個程式就好。
- 握手要立刻回：這段擋在錄音前面。**不能在握手時等後端就緒**；後端的準備放到 `audio-start` 之後（見「時序」）。
- CLI 的逾時：連線 3 秒、等 `info` 5 秒（以遠端 daemon 為準）。

### VAD 能力

| `rtfs_vad` | 意思 | daemon 要做的 |
|---|---|---|
| `never` | 不會自己判斷講完 | 等 `audio-stop` 才給結果 |
| `optional` | 要求了才會 | 要求的方式還沒定，目前不要宣告這個值 |
| `always` | 一定會 | 判斷講完時送 `voice-stopped` 或直接送 `transcript`；CLI 沒要求 VAD 時也一樣 |

- 宣告 `always` 要確定後端真的會自己停：宣告了但不會停，`listen --vad` 就會一直錄下去。
- 用 `wyoming.ASRProgram.SetVAD` 設定，`requires_external_vad` 會跟著設好。
- **別人的 server 沒有 `rtfs_vad`**：CLI 看 `requires_external_vad`，明確寫 `false` 的當成 `always`，沒寫或 `true` 是 `never`。

## 一次辨識

```
CLI                                   daemon
 │ transcribe {language, context}  ──▶
 │ audio-start {rate, width, channels, timestamp} ──▶   開始準備後端（不能阻塞）
 │ audio-chunk … (每段 100 ms)     ──▶   還沒準備好就先暫存
 │                                 ◀── transcript-start / transcript-chunk … / transcript-stop（串流才有）
 │                                 ◀── voice-stopped（自己判斷講完時，可選）
 │ audio-stop {timestamp}          ──▶
 │                                 ◀── transcript {text}
 └ 斷線
```

### CLI → daemon

| 事件 | data | 說明 |
|---|---|---|
| `transcribe` | `language`（可選）、`context`（可選）、`transcript_names`／`transcript_terms`（可選） | 開始一次辨識，重設上一次的參數。見「每次辨識的參數」 |
| `audio-start` | `rate: 16000`、`width: 2`、`channels: 1`、`timestamp: 0` | 音訊格式固定，不是這個格式的就回 `error` 並斷線。後端要別的格式由 daemon 自己轉 |
| `audio-chunk` | 同上的格式欄位、`timestamp`（這段開頭的毫秒數）；payload 是 PCM | 每段 3200 bytes（100 ms），最後一段可能較短 |
| `audio-stop` | `timestamp`（音訊總長的毫秒數） | 音訊結束 |

### daemon → CLI

| 事件 | data | 說明 |
|---|---|---|
| `transcript-start`、`transcript-stop` | 無 | 串流結果的開頭和結尾，CLI 目前忽略，送不送都可以 |
| `transcript-chunk` | `text` | 部分結果，**每個都是到目前為止的完整文字**，取代上一個（Wyoming 1.11 起的語意）。CLI 轉成 rtfs 的 `partial` |
| `voice-started` | 無 | 偵測到開始說話。CLI 目前忽略（日後可能轉給 rtfs） |
| `voice-stopped` | 無 | 判斷講完。CLI 收到就停止錄音、送 `audio-stop`，然後等 `transcript` |
| `transcript` | `text` | 最終結果，**每次辨識只送一次**。CLI 收到就輸出 `done` 並斷線 |
| `error` | `text` | 這次辨識失敗。CLI 把 `text` 顯示給使用者，所以要是**給人看的一行中文**（例如「連不到 Home Assistant：…」）。官方的 `code` 欄位 CLI 不看 |

## 時序

- **錄音不等後端**：`audio-start` 之前不能做任何會等後端的事。
- 啟動或喚醒後端、建立 API 連線（HTTP 請求、WebSocket……）都在收到 `audio-start` 之後**與錄音並行**進行。
- 還沒準備好時，音訊先暫存或直接串流進去；**不能讓 CLI 的寫入卡住，也不能丟掉開頭**。
- 用 Go 寫的 daemon，`daemon.Backend.Start` 不能阻塞，就是為了這個。
- 要很久才能就緒的後端（例如要載入模型），在 daemon 自己啟動時就先準備好。
- **提早給結果**：daemon 判斷講完時，可以在 `audio-stop` 之前就送 `transcript`。CLI 收到後會停止錄音並斷線，**不會再送 `audio-stop`**；之後還在路上的音訊直接丟掉。
- **給結果的時限**：CLI 送出 `audio-stop` 後最多等 60 秒，超過就當成失敗。

## 每次辨識的參數

都放在 `transcribe` 事件裡，每次重新開始，不沿用上一次的。

- **`language`**：BCP-47（例如 `zh-TW`），沒有時用 daemon 自己的預設。**由 daemon 轉成後端要的代碼**（例如 Gemini Live 要 `cmn-Hant-TW`、wyoming-faster-whisper 要 `zh`），也用它挑跟語系有關的內容（prompt 等）。
  - 比對規則（Go 的 daemon 用 `internal/lang`）：先找完整代碼，再從結尾一段一段去掉（`zh-Hant-HK` → `zh-Hant` → `zh`），不分大小寫。較長的設定不能涵蓋較短的代碼（`zh-TW` 的設定不套用到 `zh`）。
  - 對應表與內容要能用設定改，不寫死在程式裡；沒對到的代碼原樣交給後端，或用不分語言的備案。
- **`context.intent`**：使用者現在在做什麼（例如 `launcher`），開放的字串。沒有、不認得、或 `context` 不是預期的結構，都當成預設，不能因此中斷辨識。怎麼用由 daemon 決定：對應一份 prompt、一組熱詞，或忽略。
- **`transcript_names`／`transcript_terms`**：熱詞（字串清單，names 優先），可以和 daemon 自己設定的熱詞合併。CLI 目前還不會送（`terms.txt` 還沒做），但 daemon 要接受。

Go 寫的 daemon 從 `daemon.Request` 拿到 `Language`、`Intent`、`Names`、`Terms`。

## 用 Go 寫 daemon

轉接型的 daemon 只要實作 `internal/daemon` 的兩個介面，Wyoming 那一側（握手、事件解析、音訊格式檢查、斷線取消）由 `daemon.Handle` 處理：

- `Backend.Info()`：回傳 `info` 裡的程式，用 `SetVAD` 宣告 VAD 能力。
- `Backend.Start(ctx, req, send)`：開始一次辨識，不能阻塞。
  - `send` 送回 `transcript`、`transcript-chunk`、`error` 等事件，可以在任何 goroutine 呼叫。
  - `ctx` 在 CLI 斷線或 daemon 結束時取消，後端要跟著中止。
- `Session.Write(pcm)`：收到一段音訊。後端已經結束（例如提早給了結果）時直接丟掉，不能卡住。
- `Session.End()`：音訊結束。

log 用 `log/slog` 寫到 stderr，由 journald 收。辨識結果是使用者說的話，只在 `--debug` 時記錄。
