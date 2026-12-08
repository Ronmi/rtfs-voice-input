# 查證：現成的語音辨識 server

寫新 daemon、或考慮直接接現成 server 時參考（2026-11-26，讀官方 README／原始碼）。實際跑起來的結果在 `docs/benchmarks.md`。

共同點：都吃 16 kHz 單聲道；差異在取樣格式、結束訊號、部分結果的表示法。

| 專案 | 傳輸 | 音訊 | 結束訊號 | 部分結果 | 熱詞 | 備註 |
|---|---|---|---|---|---|---|
| wyoming-faster-whisper 3.10 | Wyoming（tcp／unix／stdio） | int16 | `audio-stop` | 只有 qwen3-asr 後端串流 | `--initial-prompt` | 後端可選 faster-whisper、funasr（SenseVoice）、sherpa-onnx、qwen3-asr；`--vad-endpointing`（Silero） |
| WhisperLive | WebSocket，開頭送 JSON 選項 | float32（也可 int16） | 二進位 `END_OF_AUDIO` | segments 加 `completed` | `hotwords`、`initial_prompt` | 有 CPU（faster-whisper）、OpenVINO |
| whisper_streaming | 純 TCP | S16LE | 關 socket | 純文字行，無 partial／final 之分 | 無 | 已被 SimulStreaming 取代 |
| SimulStreaming | 純 TCP | S16LE | 未記載 | JSONL 加 `is_final` | `--init_prompt` | README：CPU 太慢、跟不上即時 |
| sherpa-onnx 串流 | WebSocket | float32 | 文字 `Done` | 回應欄位未查到 | 未查到 | 有中英雙語串流 zipformer／paraformer（2023）；內建 endpointing |
| sherpa-onnx 非串流 | WebSocket | 自訂 header 加 float32 | `Done` | 純文字 | 無 | 支援 SenseVoice（只能非串流） |
| FunASR runtime | WebSocket，開頭 JSON（`mode`: offline／online／2pass） | PCM | `{"is_speaking": false}` | `2pass-online` 即時、`2pass-offline` 句尾修正 | `hotwords` 帶權重 | 文件只提 Paraformer，SenseVoice 未確認 |
| Vosk | WebSocket，可選 `config` | 16-bit PCM | `{"eof" : 1}` | Kaldi partial／result | `phrase_list` | 中文模型細節未查；部分模型要約 16 GB RAM |

## wyoming-faster-whisper 的細節

- 熱詞只來自 server 參數 `--initial-prompt`（或 HA 的 entity 名稱），不看 Wyoming `transcribe` 事件裡的 `transcript_names`／`transcript_terms`，所以每次請求不能帶不同的熱詞。
- SenseVoice（funasr 後端）不吃 `--initial-prompt`。
- Qwen3-ASR 的串流模式（`--qwen3-asr-streaming`）在 PyPI 的 3.9.1 還沒有，只在上游 master（尚未發布的 3.10.0）。
- 兩個非語音過濾的選項 `--vad-filter`、`--vad-clip`（Silero VAD）預設都關。`--vad-clip` 偵測不到語音時會改送完整音訊（原始碼 `vad.py`），所以擋不了純噪音。
- 認不認得 `zh-TW` 這種語言代碼：它的 `languages.py` 看起來會正規化，未確認。
- qwen3-asr 與 faster-whisper 後端都能用 `--model <目錄>` 載入本機的權重（qwen3-asr 是 split decoder 格式）。
