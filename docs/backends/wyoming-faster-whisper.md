# 後端：wyoming-faster-whisper（Whisper small／Qwen3-ASR）

[wyoming-faster-whisper](https://github.com/OHF-Voice/wyoming-faster-whisper) 是現成的 Wyoming 語音辨識 server，CLI 直接連，不需要我們自己的 daemon。本專案提供兩種設定，各一個 systemd user unit：

| unit | 模型 | 特色 |
|---|---|---|
| `rtfs-voice-input-whisper.service` | Whisper small（int8）＋ initial prompt | 目前最準，直接輸出繁體；停止錄音後要等約 1.5 秒（效能較高的 CPU power profile） |
| `rtfs-voice-input-qwen3.service` | Qwen3-ASR 0.6B（ONNX int4） | 停止錄音後約 0.4～0.9 秒；英文不錯；**輸出簡體**（要轉繁體就在後處理排 opencc，見 `docs/postprocess.md`）；prompt 沒有效果 |

比較的細節見 `docs/benchmarks.md`。兩個都綁 `tcp://127.0.0.1:10300`（跟其他後端一樣），同時只能啟用一個。

以下路徑都在家目錄底下，不動系統的 Python；不要了就整個刪掉（見最後一節）。

## 1. 建立 venv

需要 [uv](https://docs.astral.sh/uv/)。

```sh
B=~/.local/share/rtfs-voice-input
uv venv --python 3.13 $B/venvs/wyoming-faster-whisper
VIRTUAL_ENV=$B/venvs/wyoming-faster-whisper uv pip install 'wyoming-faster-whisper[qwen3_asr]==3.9.1'
```

- Whisper 不需要額外套件；`qwen3_asr` 這個 extra 是給 Qwen3 用的（onnxruntime、tokenizers）。兩個都不需要 torch。
- 版本先釘在 3.9.1（2026-11 PyPI 上的最新版）。Qwen3 的串流模式要等 3.10.0 發布。

## 2. 下載模型

第一次啟動時會自動下載。先不加 `--local-files-only` 手動啟動一次，看到 `Ready` 就按 Ctrl+C：

```sh
B=~/.local/share/rtfs-voice-input
# Whisper small（約 250 MB；另外會把 openai/whisper-tiny 的 tokenizer 抓到 ~/.cache/huggingface）
$B/venvs/wyoming-faster-whisper/bin/wyoming-faster-whisper --uri tcp://127.0.0.1:10399 \
    --data-dir $B/models --stt-library faster-whisper --model small-int8 --language zh
# Qwen3-ASR 0.6B（約 750 MB）
$B/venvs/wyoming-faster-whisper/bin/wyoming-faster-whisper --uri tcp://127.0.0.1:10399 \
    --data-dir $B/models --stt-library qwen3-asr --language zh
```

unit 裡有 `--local-files-only`：開機時不連網路，模型不在就直接失敗，不會在背景偷偷下載。

## 3. Whisper 的 prompt

Whisper 的 unit 從 `~/.config/rtfs-voice-input/whisper-prompt.txt` 讀 initial prompt，**檔案不存在就無法啟動**。內容是一句話，不是一行一個詞：Whisper 會把它當成「前一段文字」，所以要寫成繁體中文、夾英文的句子，順便把你常講的人名、app 名稱、術語放進去。例如：

```
以下是台灣華語，常夾雜英文，例如 Teams、Firefox、VS Code、npm install、PR、merge、master branch。
```

實測發現 prompt 的作用不只是收錄的詞：有了它，沒收錄的詞也變準，輸出也統一成繁體。改完 prompt 要重啟服務才生效。太長會被截斷（Whisper 的 prompt 上限約 220 個 token）。

## 4. 安裝並啟用 unit

deb 已經把 unit 裝在 `/usr/lib/systemd/user/`（預設不啟用），直接啟用：

```sh
systemctl --user enable --now rtfs-voice-input-whisper.service    # 或 rtfs-voice-input-qwen3.service
```

沒有用 deb、從原始碼安裝時，unit 不在 `/usr/lib/systemd/user/`：把 `dist/systemd/` 裡要用的 `.service` 複製到 `~/.config/systemd/user/`，再 `systemctl --user daemon-reload`。

**換後端**：先停用目前的，再啟用另一個。例如從 Whisper 換到 Qwen3：

```sh
systemctl --user disable --now rtfs-voice-input-whisper.service
systemctl --user enable --now rtfs-voice-input-qwen3.service
```

其他後端（HA、Gemini）也是一個 `.service`，換的方式一樣。

## 5. 確認

```sh
journalctl --user -u rtfs-voice-input-whisper -f             # 看到 Ready 才算啟動完成
(sleep 4; echo stop; sleep 5) | rtfs-voice-input listen      # 講 4 秒
```

測試音檔（`expected.tsv` 的格式見 `script/bench.py`）：

```sh
python3 -I script/bench.py --realtime rtfs-voice-input tcp://127.0.0.1:10300 ~/.local/share/rtfs-voice-input/samples/a
```

## 6. 調整

用 `systemctl --user edit <unit>` 加 drop-in 覆寫 `ExecStart`（要先寫一行空的 `ExecStart=` 清掉原本的）。可能會調的參數：

- `--cpu-threads`：3.9.1 的預設是 4，在 i5-1334U（2 大核＋8 小核）上剛好最慢（約慢一倍）；2、8、12 都差不多，unit 用 2（CPU 用得最少）。換機器要重新量。
- `--model`：Whisper 可換 `base-int8`（較快、較不準）或 `medium-int8`（較準、在 CPU 上大概太慢）。
- `--language`：預設 `zh`。CLI 用 `--language` 指定時以 CLI 為準；3.9.1 會自己把 BCP-47 換成模型要的代碼（`zh-TW` 在 Whisper 先試完整代碼、再去掉地區變成 `zh`，都不認得就自動偵測，不會失敗；Qwen3 也是先試完整代碼再去掉地區）。

## 7. 移除

```sh
systemctl --user disable --now rtfs-voice-input-whisper.service rtfs-voice-input-qwen3.service
rm ~/.config/systemd/user/rtfs-voice-input-{whisper,qwen3}.service    # 從原始碼安裝、複製過 unit 的話
rm -r ~/.local/share/rtfs-voice-input/venvs/wyoming-faster-whisper ~/.local/share/rtfs-voice-input/models
```

`~/.cache/huggingface/hub/models--openai--whisper-tiny` 是 Whisper 的 tokenizer，其他 Hugging Face 的程式也可能用到，要不要刪自己決定。
