# 查證：Cool-Whisper（台大的台灣中英夾雜 Whisper）

評估要不要試的時候查的（2026-11-27，Hugging Face API 與模型頁、論文；論文經擷取工具讀取，部分內容是摘要）。結論是不試；決定不在這裡記。

## 取得

- 兩個 repo，最後更新都是 2024-07-18，模型頁寫著「因為隱私安全疑慮，本模型將暫時下架」：
  - `andybi7676/cool-whisper`：CTranslate2 格式（faster-whisper 直接能讀），`model.bin` 約 1.5 GB（fp16）。
  - `andybi7676/cool-whisper-hf`：transformers 格式，`model.safetensors` 約 3 GB。
- 兩個都設成 gated（手動核准）：檔案清單和 README 看得到，下載權重要登入並等作者核准。是否還會核准不知道。
- 授權 CC BY-NC-SA 4.0（不可商用）。

## 模型

出自論文 "Leave No Knowledge Behind During Knowledge Distillation"（Tseng et al.，arXiv 2407.10603，2024-07；方法叫 K2D）。

- 結構：encoder 32 層（沿用 Whisper large-v2，訓練時凍結）、decoder 2 層（取 large-v2 的第一層與最後一層初始化），跟 Distil-Whisper 一樣的做法。參數量論文沒寫，從權重大小推算約 7.5 億。
- 訓練資料：約 6 萬小時的台大課堂錄音，沒有人工標註，以中英夾雜為主；用 large-v2 產生的文字當答案，再用 Whisper base 過濾。論文沒提到下架或隱私的事。
- 準度（MER，中文算字、英文算詞，越低越好）：

| 測試集 | Whisper large-v2 | Cool-Whisper（K2D composite） |
|---|---|---|
| COOLTEST（自建，5 小時） | 13.96 | 11.44 |
| NTUML2021（台大機器學習課） | 7.35 | 6.09 |
| CommonVoice 16 zh-TW | 9.07 | 7.62 |
| ASCEND（香港中英夾雜對話） | 25.69 | 17.86 |

- 論文只跟 large-v2 和自己的變體比。MediaTek 在 Breeze-ASR-25 的比較表裡，ASCEND 上 Breeze 17.74、Cool-Whisper 19.71，其他測試集互有勝負。
- 速度：論文說模型小一半、生成快約 5 倍（RTF，GPU）。省下的是 decoder；encoder 跟 large-v2 一樣大，而短句的耗時主要在 encoder（Whisper 一律補到 30 秒再算），所以在 CPU 上推估跟 Breeze-ASR-25 差不多（未實測）。
- 輸出繁體或簡體：論文沒說。

## 來源

- https://huggingface.co/andybi7676/cool-whisper
- https://huggingface.co/andybi7676/cool-whisper-hf
- https://arxiv.org/abs/2407.10603
- Breeze-ASR-25 的比較表：https://huggingface.co/MediaTek-Research/Breeze-ASR-25
