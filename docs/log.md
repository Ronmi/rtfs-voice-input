# 紀錄

`listen` 可以把每次的錄音與辨識結果存下來，留給日後評估、微調模型用。預設關閉，因為說過的每句話都會留在硬碟上。為什麼這樣設計見 `INTENT.md`「紀錄」。

## 打開

寫在 `~/.config/rtfs-voice-input/config.yaml`：

```yaml
log: true
log-dir: /path/to/log   # 選填，預設 $XDG_DATA_HOME/rtfs-voice-input/log（~/.local/share/rtfs-voice-input/log）
```

- 改完不用重啟任何服務，下一次 `listen` 就生效。
- 寫紀錄失敗時只在 stderr 留一行警告，辨識照常進行。
- 只有 `listen` 會記，`transcribe`（測試用）不記。

## 記什麼

| 情況 | 錄音 | 紀錄 |
|---|---|---|
| 辨識成功（`done`） | 留 | 一筆 `result` |
| 辨識失敗（daemon 錯誤、斷線、逾時） | 留，日後可以重新辨識 | 一筆 `result`，帶 `error` |
| 取消（`cancel`、錄音中 stdin EOF、SIGTERM） | 不留 | 不記 |
| 沒錄到任何聲音 | 不留 | 不記 |

## 檔案

```
log/
  2026-11.jsonl                       每月一個，一行一筆，只往後加
  2026-11/20261130-153012-ab12.wav    16 kHz、16-bit、單聲道 PCM，送給 daemon 的完整音訊
```

- 月份依 `id` 的日期。
- 目錄權限 0700，檔案權限 0600。
- 錄音中先寫到 `log/.rec-*.wav`，結束時改名或刪除；程式被強制結束時可能留下這種暫存檔，可以直接刪。
- 不會自動刪除。容量約每秒 32 KB（一天 100 句約 16 MB）。

## 每一行的欄位

```json
{"type":"result","id":"20261130-153012-ab12","time":"2026-11-30T15:30:10+08:00",
 "language":"zh-TW","intent":"launcher",
 "audio":"2026-11/20261130-153012-ab12.wav","duration_ms":2100,"latency_ms":380,
 "backend":{"uri":"tcp://127.0.0.1:10300","name":"rtfs-voice-input-gemini","version":"0.0.1","model":"gemini-3.5-flash-lite"},
 "raw":"打開火爐","text":"打開火狐"}
```

| 欄位 | 說明 |
|---|---|
| `type` | 目前只有 `result`。日後的 `feedback`、重新標註會用別的 `type` 往後加，以 `id` 對應 |
| `id` | 跟 `done` 事件的 `id` 相同；失敗的沒有 `done`，另外產生 |
| `time` | 開始錄音的時間 |
| `language`、`intent` | 這次的語系與 intent（含設定檔的預設）；沒有就省略 |
| `audio` | wav 檔，相對於紀錄目錄 |
| `duration_ms` | 錄音長度 |
| `latency_ms` | 錄音結束到收到結果；daemon 自己判斷講完、提前給結果時沒有這個欄位 |
| `backend` | daemon 的位址，以及握手時 `info` 裡的程式名稱、版本、第一個已安裝的模型 |
| `raw` | daemon 給的結果（後處理前）；失敗時沒有 |
| `text` | 送給 rtfs 的結果（後處理後）；失敗時沒有 |
| `error` | 失敗的原因；成功時沒有 |

只記最終結果，不記 `partial`。

## 查詢的例子

```sh
cd ~/.local/share/rtfs-voice-input/log
jq -r 'select(.raw != .text) | [.raw, .text] | @tsv' 2026-11.jsonl   # 後處理改過的句子
jq -r 'select(.error) | .audio' *.jsonl                               # 失敗的錄音
```
