# 查證：Home Assistant 的語音辨識 API

寫 `daemon ha` 時查的外部事實（2026-11-26，讀 home-assistant/core dev 分支與 hass-nabucasa main 的原始碼）。安裝與設定在 `docs/backends/ha.md`，依這些事實做的取捨在 `INTENT.md` 的「HA daemon」。

## REST API

- `POST /api/stt/<entity id>`，`Authorization: Bearer <long-lived token>`；`X-Speech-Content: format=wav; codec=pcm; sample_rate=16000; bit_rate=16; channel=1; language=<語言>`，六個欄位都必填。
- 請求內容由 HA 邊收邊交給引擎，所以可以邊錄邊上傳（chunked）。
- 回應 `{"text": ..., "result": "success"|"error"}`；引擎出錯時仍是 HTTP 200，`result` 為 `error`。
- 這個 endpoint 沒有寫在官方 REST 文件裡。
- 沒有熱詞或 prompt 欄位。
- 沒有 `stt/stream` 之類的 WebSocket 指令。

## HA Cloud

- entity id：新安裝是 `stt.home_assistant_link`，舊安裝沿用 `stt.home_assistant_cloud`，要到「開發者工具 → 狀態」確認。
- 只吃 16 kHz、16-bit、單聲道。
- **兩種引擎，無法每次請求自己選**：v2 啟用時，只要語言能對應到 v2 清單就走 v2（`zh-TW` 會變成 `zh`），所以想用舊引擎只能到 Labs 關掉 v2。
  - 舊的（Azure）：語言要帶地區。中文相關的只有 `zh-TW`、`zh-HK`、`zh-CN`、`zh-CN-shandong`、`zh-CN-sichuan`、`yue-CN`、`wuu-CN`，**沒有 `zh-Hant`**。
  - **STT v2**（Labs 的實驗功能 `stt_v2`）：語言只看 `-` 前面，`zh-TW`／`zh-HK` 都變成 `zh`，可能輸出簡體。**引擎自己判斷講完**（endpointing 固定開啟），判斷到就提早回結果，不再讀剩下的音訊。沒有部分結果。語言不在 v2 清單裡時自動退回舊引擎。

## 能不能從外部得知引擎要不要外部 VAD

- REST 的 `GET /api/stt/<entity>`、WebSocket 的 `stt/engine/list`、entity 的狀態與屬性都**沒有**。
- 唯一的管道是 WebSocket 的 `assist_pipeline/run`（`start_stage` 與 `end_stage` 都設 `stt`）：`stt-start` 事件帶有 `audio_processing`（含 `requires_external_vad`），在引擎開始讀音訊之前送出。HA 是用這次請求的 metadata 向 entity 取得 `audio_processing`，所以應該反映這次實際走的引擎（v2 或退回舊引擎），但 HA Cloud 這部分的覆寫沒查。
- 代價：每次辨識都要走 pipeline，需要一個 STT 引擎設成目標 entity 的 pipeline（不指定時用偏好的 pipeline），語言也來自 pipeline 設定；而且要等辨識開始才知道，握手時仍然不知道。引擎自己判斷講完時，pipeline 只在拿到結果之後才送 `stt-vad-end`，沒有額外的即時資訊。

## Google Generative AI 整合

提供 STT entity（例如 `stt.google_ai_stt`），用的模型與 prompt 在 HA 那邊設定，支援 `zh-TW`。從停止錄音到拿到結果的時間看起來，HA 是收完整段音訊才送給 Gemini，沒有邊收邊送。
