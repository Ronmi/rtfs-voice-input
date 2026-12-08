# 後端：Gemini API

直接呼叫 Google Gemini API，有兩個 daemon。兩個都是 `rtfs-voice-input` 的子指令（Go 寫的，不需要另外安裝套件），各有一個 systemd user unit（登入時啟動、常駐）：

| daemon | unit | 模型（預設） | 特色 |
|---|---|---|---|
| `daemon gemini-live` | `rtfs-voice-input-gemini-live.service` | `gemini-3.5-transcribe-live` | 專用的串流語音辨識。邊講邊送，**停止錄音後約 0.3 秒**就有結果；講話時有部分結果。直接輸出繁體。會改寫用詞（「打開」→「開啟」），不吃 prompt，只能給熱詞 |
| `daemon gemini` | `rtfs-voice-input-gemini.service` | `gemini-3.5-flash-lite` | 一般 API。停止錄音後才送出整段音訊，約 1～2 秒。**可以用自己的 prompt**（預設是內建的聽寫 prompt）。偶爾會流暢地編造（「練鼓」→「下班了」） |

比較與實驗的細節見 `docs/benchmarks.md`，API 的查證見 `docs/research/gemini-api.md`。兩個都綁 `tcp://127.0.0.1:10300`（跟其他後端一樣），同時只能啟用一個。

## 費用與隱私

- 每句話都會送到 Google。**免費層的資料可能被拿去改進產品**；付費層（AI Studio 的 key 連結到付費帳戶）不會。
- 價格（2026-11，付費層）：`gemini-3.5-transcribe-live` 約每分鐘 0.009 美元；flash-lite 依 token 計，一秒音訊約 32 個 token。都有免費額度。
- 碰到每分鐘的請求上限時會失敗，錯誤訊息會寫「上限（429）」，rtfs 會顯示給使用者。

## 1. API key

到 [AI Studio](https://aistudio.google.com/) 建立 API key，寫進設定檔（不能放命令列）：

```sh
mkdir -p ~/.config/rtfs-voice-input
echo 'gemini-api-key: <你的 key>' >> ~/.config/rtfs-voice-input/config.yaml
chmod 600 ~/.config/rtfs-voice-input/config.yaml
```

也可以用環境變數 `RTFS_VOICE_INPUT_GEMINI_API_KEY`。

## 2. 安裝並啟用 unit

deb 已經把 unit 裝在 `/usr/lib/systemd/user/`（預設不啟用），直接啟用：

```sh
systemctl --user enable --now rtfs-voice-input-gemini-live.service    # 或 rtfs-voice-input-gemini.service
```

沒有用 deb、從原始碼安裝時，unit 不在 `/usr/lib/systemd/user/`：把 `dist/systemd/` 裡要用的 `.service` 複製到 `~/.config/systemd/user/`，再 `systemctl --user daemon-reload`。執行檔不在 `/usr/bin` 時，用 `systemctl --user edit` 覆寫 `ExecStart`（寫法見 `ha.md`）。

**換後端**：先停用目前的，再啟用另一個，例如：

```sh
systemctl --user disable --now rtfs-voice-input-gemini-live.service
systemctl --user enable --now rtfs-voice-input-gemini.service
```

## 3. 確認

```sh
(sleep 4; echo stop; sleep 5) | rtfs-voice-input listen      # 講 4 秒
journalctl --user -u rtfs-voice-input-gemini-live -f
python3 -I script/bench.py --realtime rtfs-voice-input tcp://127.0.0.1:10300 ~/.local/share/rtfs-voice-input/samples/a
```

手動執行（不經過 systemd，例如同時比較兩個後端）：

```sh
rtfs-voice-input daemon gemini-live --uri tcp://127.0.0.1:10330 --debug
```

## 4. 設定

設定可以寫在 `config.yaml`（key 跟參數同名），或用 `systemctl --user edit` 覆寫 `ExecStart`。例如：

```yaml
gemini-live-vocabulary:
  - VS Code
  - Firefox
```

改完要重啟 daemon：`systemctl --user restart rtfs-voice-input-gemini-live.service`。

### `daemon gemini-live`

| 設定 | 預設 | 說明 |
|---|---|---|
| `gemini-live-model` | `gemini-3.5-transcribe-live` | |
| `gemini-live-language` | `zh-TW` | CLI 沒指定語系時用的語系（BCP-47），一樣經過下面的對應表 |
| `gemini-live-languages` | `zh-TW`、`zh-Hant` → `cmn-Hant-TW`；`zh-CN`、`zh-Hans` → `cmn-Hans-CN` | 語系 → Gemini 的語言代碼。比對時先找完整代碼，再從結尾一段一段去掉（`zh-Hant-HK` 會對上 `zh-Hant`），不分大小寫；沒對到的原樣送出（`en-US`、`ja-JP` 這類 Gemini 認得）。設定了就**整張取代**內建的，要保留台灣華語記得一起寫。文件的語言表沒有台灣華語，但實測 `cmn-Hant-TW` 可用而且輸出繁體 |
| `gemini-live-mode` | `verbatim` | `smart` 會去掉贅詞、整理格式，但也會刪掉重複的話（「測試一下，測試一下」→「測試一下」） |
| `gemini-live-vocabulary` | 無 | 熱詞清單。設定檔裡寫成 YAML 清單；命令列用逗號分隔；環境變數會依空白切開，含空白的詞（`VS Code`）不能用。上限 1000 個，建議 100 個以內。實測會把念的中文名稱換成清單裡的英文（「火狐」→「Firefox」） |

每次辨識都開一條新連線（約 0.2 秒，跟音訊並行，不會增加等待），所以熱詞每次都可以不同：CLI 送來的 Wyoming `transcript_names`／`transcript_terms` 會跟清單合併。

### `daemon gemini`

| 設定 | 預設 | 說明 |
|---|---|---|
| `gemini-model` | `gemini-3.5-flash-lite` | 任何吃音訊的模型；`gemini-3.5-transcribe` 不行（不接受 prompt） |
| `gemini-language` | `zh-TW` | CLI 沒指定語系時用的語系（BCP-47） |
| `gemini-prompts` | 無 | 語系 → 系統指令的檔案，例如 `ja: /home/me/prompts/ja.txt`。比對規則同 `gemini-live-languages` |
| `gemini-thinking` | 不設定 | `minimal`、`low`……；實測不設定跟 `minimal` 差不多 |

系統指令依這次的語系，照下面的順序找第一個對得上的：

1. `gemini-prompts` 裡設定的檔案。
2. 內建的台灣華語聽寫 prompt（`zh-TW`、`zh-Hant`），內容在 `internal/daemon/gemini/prompt.txt`。
3. 內建的通用 prompt（`internal/daemon/gemini/prompt-generic.txt`，英文），帶入語系代碼並要求照說的語言逐字轉錄、不要翻譯。

自己的語言常用的話，建議照 `prompt.txt` 的寫法放一份自己語言的 prompt：通用 prompt 沒有語境與例子，準度沒實測過。

寫 prompt 的經驗（見 `docs/benchmarks.md`）：

- **例子的影響非常大**，模型很容易照抄例子。例子要用你真的會講、但不會被誤用的詞；測試 prompt 時，例子不能用測試句裡的詞，不然成績會灌水。
- **給語境比給熱詞清單有用**。熱詞清單會讓模型把聽起來不像的詞硬套成清單裡的詞（「TG」→「Teams」）。
- 語境要符合實際講的內容。只寫「launcher 指令」會讓一般句子變差；通用的聽寫語境對指令句也沒有變差。

CLI 送來的熱詞會附在 prompt 後面，並註明「只有確實聽到時才用」（中文語系用中文寫，其他語系用英文）。

## 5. 移除

```sh
systemctl --user disable --now rtfs-voice-input-gemini{,-live}.service
rm ~/.config/systemd/user/rtfs-voice-input-gemini*.service    # 從原始碼安裝、複製過 unit 的話
```

再把 `config.yaml` 裡的 `gemini-api-key` 刪掉，必要時到 AI Studio 撤銷 key。
