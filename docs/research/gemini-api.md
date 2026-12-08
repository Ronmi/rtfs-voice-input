# 查證：Gemini API 的語音辨識

寫 `daemon gemini`／`daemon gemini-live` 時查的外部事實（2026-11-26，aistudio.google.com 的文件與 go-genai 原始碼；文件經擷取工具摘要，細節可能有出入；2026-11-27 補上大模型的部分）。安裝與設定在 `docs/backends/gemini.md`，實測在 `docs/benchmarks.md`。

## 模型

- 有專用的語音辨識模型（2026-08 推出，穩定版，有免費層）：`gemini-3.5-transcribe`（一般 API）與 `gemini-3.5-transcribe-live`（Live API，WebSocket 串流）。可設定 `languageCodes`、`customVocabulary`（熱詞，上限 1000、建議 100 以內）、`mode`（`VERBATIM`／`SMART`）。文件的語言表只有簡體普通話與繁體粵語，但實測 `cmn-Hant-TW` 可用而且輸出繁體。
- `gemini-3.5-transcribe` 不接受系統指令（400：Developer instruction is not enabled）。
- 對話用的 Live 模型（`gemini-3.8-live` 等）都只能輸出語音，「讓模型照抄使用者的話」不可行。
- 一般模型（例如 `gemini-3.5-flash-lite`）可以收音訊加自由的 prompt，但只能整段送出，沒有邊收邊處理。
- AI Studio 的 key 用 `models.list` 查得到的、比 flash-lite 大的有 `gemini-3.8-flash`、`gemini-3.1-pro-preview` 等（2026-11-27）。

## Live API

- 可以手動控制一句話的開始與結束（關掉自動 VAD，送 `activityStart`／`activityEnd`）。也有伺服器端 VAD 與 `voiceActivity` 事件。
- 連線建立後不能改設定；連線最長約 10 分鐘。
- `activityEnd` 之後的 `generation_complete` 才是最終結果（中途停頓也會有 `generation_complete`）。
- 只在 `v1beta`；go-genai v1.78 起預設 API 版本改成 `v1`，用 Live 要明確指定 `v1beta`。

## 思考程度

- 3.5 flash-lite：`thinking_budget: 0` 會 400；不設或 `thinking_level: minimal` 可以。
- 3.8-flash：不支援 `minimal`（400）；`low` 與 `thinkingBudget: 0`（關閉思考）都接受。同一段音訊實測：不設時用約 30 個思考 token，`low` 與關閉都是 0。

## 其他

- 價格（付費層，2026-11）：transcribe-live 約每分鐘 0.009 美元，transcribe 約 0.005 美元；flash-lite 依 token 計，一秒音訊約 32 個 token。3.8-flash 沒查。
- 免費層的資料可能被拿去改進產品；付費層不會。
- 一般 API 有每分鐘請求上限（429）。
- go-genai 預設不重試。
- Google Cloud 的 Chirp 3 明確支援 `cmn-Hant-TW`、熱詞與串流，但要 GCP 專案，不能用 AI Studio 的 key。
