# 查證：還沒測的語音辨識候選

找「跟目前不同的現成後端」時查到的（2026-11-27，模型頁、Hugging Face API、廠商頁面與第三方評測；搜尋結果經工具摘要，都沒有實際跑過）。已經測過的在 `docs/benchmarks.md`，Cool-Whisper 另見 `docs/research/cool-whisper.md`。

## 本機

### X-ASR zh-TW/en 串流（`Luigi/x-asr-zh-tw-en-streaming-native-demo`）

- sherpa-onnx 的串流 zipformer2 transducer（480 ms 區塊、int8），中英夾雜，直接輸出台灣繁體：把原模型的 `tokens.txt` 用 OpenCC `s2twp` 轉過，辨識結果跟原模型一樣，沒有額外耗時。
- 模型頁的數據：Common Voice 17 zh-TW 500 段，繁體 CER 6.75%；Jetson Nano 2 條執行緒可即時。
- 檔案：`encoder.int8.onnx`、`decoder.onnx`、`joiner.int8.onnx`、`tokens.txt`（另有 `tokens_simplified.txt`）。Apache-2.0，2026-06 更新，個人發佈的 demo repo，下載數 0。訓練流程與評測在 github.com/vieenrose/jetson-stt（沒讀）。
- 模型頁提醒：串流模型要在結尾補約 2 秒靜音，才會吐出最後的字。
- 跟 wyoming-faster-whisper 3.9.1 的關係（讀本機原始碼 `sherpa_handler.py`）：sherpa 後端有串流模式（`--sherpa-streaming`，用 `OnlineRecognizer.from_transducer`），用 glob 找 `encoder*.onnx`／`joiner*.onnx`（優先 int8）與 `tokens.txt`，也會自己補結尾的靜音；檔名對得上。目前的 venv 沒有裝 `sherpa-onnx`。熱詞：sherpa 的 transducer 支援，wyoming 的 sherpa 後端有沒有接出來未確認。

### Fun-ASR-Nano-2512（`FunAudioLLM/Fun-ASR-Nano-2512`）

- 阿里通義，2025-12，約 8 億參數（音訊 encoder 加 Qwen3-0.6B），Apache-2.0；跟 SenseVoice 同一個團隊。
- 支援中、英、日與中國方言、口音；另有 31 種語言的 `Fun-ASR-MLT-Nano-2512`。
- 推論時可以帶熱詞清單（`hotwords=[...]`）與語言（`language="中文"`）。技術報告說能處理同一句裡的中英切換；第三方文章說中英切換要靠明確指定語言。
- 有 llama.cpp／GGUF 的版本（`FunAudioLLM/Fun-ASR-Nano-GGUF`），單一執行檔、內建 VAD、不需要 Python。FunASR 的 GitHub 說明寫有 OpenAI 相容的 serving（未讀細節）。
- CPU 速度：第三方文章說勉強能用，沒有具體數字。輸出應該是簡體（中國的模型，未確認）。

### 其他

- **Breeze-ASR-26**（`MediaTek-Research/Breeze-ASR-26`）：台語模型（Whisper large-v2 衍生，約 1 萬小時合成台語），輸出偏華語用字。不是華語的新版 Breeze。
- **GLM-ASR-Nano**（智譜，1.5B，17 種語言）：2026-05 加進 FunASR；沒查到熱詞或 CPU 的資料。
- **FireRedASR2**：第三方說 CPU 上慢；中英夾雜有支援但不是主打。

## 雲端

- **Soniox**：廠商頁說即時 WebSocket API 支援句中中英切換，可帶自訂語境詞彙。
- **第三方評測**（benchmarks.speko.ai）：中英混說的錯誤率 Soniox stt-rt-v5 11.8%、AssemblyAI universal-3-5-pro 9.8%、ElevenLabs scribe_v2_realtime 75.0%；沒說是不是繁體。
- **Deepgram**：文件列的 zh-TW（繁體）只有 Nova-2 與 Base；有 keyterm prompting。Nova-3 有沒有 zh-TW 沒查到。
- **Azure Speech 直接使用**、**Groq 的 whisper-large-v3-turbo**：沒有查文件。前者是 HA 舊引擎的底層（實測最快、繁體），一般認知有 phrase list（熱詞）；後者是雲端的 Whisper，一般認知吃 prompt。要用前先查證。
- **OpenAI gpt-4o-transcribe**：沒找到 zh-TW 或中英夾雜的資料。

## 來源

- https://huggingface.co/Luigi/x-asr-zh-tw-en-streaming-native-demo
- https://huggingface.co/FunAudioLLM/Fun-ASR-Nano-2512
- https://huggingface.co/FunAudioLLM/Fun-ASR-Nano-GGUF
- https://github.com/modelscope/FunASR
- https://arxiv.org/html/2509.12508v4（Fun-ASR 技術報告）
- https://ruoqijin.com/blog/asr-deep-dive-2025-2026（第三方）
- https://huggingface.co/MediaTek-Research/Breeze-ASR-26
- https://soniox.com/speech-to-text/chinese
- https://benchmarks.speko.ai/best-stt-apis-2026/
- https://developers.deepgram.com/docs/models-languages-overview
