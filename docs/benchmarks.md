# 實測紀錄

各後端與模型實際跑起來的準度、延遲、資源用量，依時間往下加。依這些結果做的決定（預設用哪個、要不要開某個選項）記在 `INTENT.md`，這裡只放方法、數據與觀察。外部系統的規格在 `docs/research/`。

## 方法

### 測試音檔

放在 `~/.local/share/rtfs-voice-input/samples/`，每個目錄有 `expected.tsv`（每行「檔名<Tab>正確答案」）。

- **`tts/`**：用 HA Cloud TTS 的台灣華語男女聲（`HsiaoChenNeural`、`YunJheNeural`）各念 8 句（人名、app 名稱、中英混說、純中文），共 16 段，16 kHz 單聲道。用 `script/gen-tts-samples.py` 產生。TTS 的發音比真人標準。
- **`a/`**：使用者錄的 6 句：「測試一下，測試一下」、「今天天氣很好，我們晚上去夜市吃東西吧」、「打開 TG」、「nora 你有空嗎」、「打開火狐」、「打開 Muse Score」。原始錄音是 48 kHz，`script/bench.py` 會自動轉成 16 kHz 暫存檔。
- **沒講話的音檔**（第二輪）：用 ffmpeg 合成 5 段 4 秒（數位靜音、小聲與大聲白噪音、粉紅噪音、低頻 brown 噪音），用來看會不會幻想。

### 工具

- `script/bench.py`：對任何 Wyoming 位址跑一組音檔。`--realtime` 照實際說話的速度送出音訊（模擬麥克風），回報「音訊送完之後還要等多久」，也就是停止錄音後的等待時間；不加的話是一次送完整個檔案，對會邊收邊處理的後端不公平。雲端測試用 `BENCH_DELAY` 讓每句之間隔幾秒，避免 429。要帶 intent 時設 `RTFS_VOICE_INPUT_INTENT`。
- `script/fwbench.sh`：順便啟動、停止 wyoming-faster-whisper。
- wyoming-faster-whisper 3.9.1 的 venv 在 `~/.local/share/rtfs-voice-input/venvs/wyoming-faster-whisper`（含 CPU 版 torch，約 1.8 GB），模型在 `~/.local/share/rtfs-voice-input/models`。Qwen3-ASR 1.7B 與 Breeze-ASR-25 的權重也留在那裡（兩個共約 5.7 GB；網路有限速時重新下載要四十分鐘以上）。

### 判定

答對的判定忽略標點、空白、大小寫與簡繁。第二輪起「喔／哦」、「三／3」算不同。

### 要注意的事

- **CPU power profile 要一致**：效能較高的 profile 耗時大約是省電 profile 的一半。筆電接上電源時會自動切換 profile，所以看起來像是電源的差別。
- **wyoming-faster-whisper 的 `--cpu-threads`**：3.9.1 的預設是 4，在這台（i5-1334U，2 大核＋8 小核）上剛好最慢，約 5.9 秒；2、8、12 都約 3.2 秒。`--beam-size 1` 對速度幾乎沒影響。
- **prompt 裡的例子不能用測試句的詞**：第一版 Gemini 詳細 prompt 的例子剛好用了測試句裡的詞（「打開」、「TG」、「火狐」），得到 6／6；換成無關的例子後只剩 3～4／6。看了測試結果才加的 prompt 規則，成績也會偏樂觀。
- **每種設定只跑一次時，差一兩句不能當結論**：同一個 flash-lite 設定三次跑出 18、14、13／22。
- 網路不穩或滿載會讓雲端的時間偏慢；同時下載大檔時要重測。

## 候選模型（2026-11-27 的狀態）

- SenseVoice-Small：非自迴歸，CPU 上極快，中文強；英文差、簡體、不吃 prompt。
- Whisper small（faster-whisper int8）：給 prompt 後本地最準、繁體，但慢。turbo 在 U 系列 CPU 上可能偏慢，沒測。
- Qwen3-ASR 0.6B：快，英文好，簡體，prompt 沒效果。
- Qwen3-ASR 1.7B、Breeze-ASR-25：第二輪測了，沒有比較好。
- FireRedASR2-AED／LLM：自己報的普通話錯字率最低，但 wyoming-faster-whisper 不支援，要自己寫 Python daemon，測試集都是大陸普通話。上面的大模型都沒有比較好，先不試。
- Moonshine：極輕量，但以英文為主，沒測。
- 雲端：HA Cloud（Azure 舊引擎、STT v2）、Gemini（透過 HA、直接用 API）。
- 還沒測的其他候選（X-ASR、Fun-ASR-Nano、Soniox 等）見 `docs/research/asr-candidates.md`；Cool-Whisper 見 `docs/research/cool-whisper.md`。

## 第一輪（2026-11-26，TTS 16 句）

省電的 CPU power profile。時間是 `transcribe` 從啟動到拿到結果，音訊長 1.9～4.7 秒。

| 後端 | 每句耗時 | 準度 |
|---|---|---|
| HA Cloud STT v2 | 1.6～3.3 秒 | 中文對；全是簡體；人名全錯，英文偶爾錯 |
| HA Cloud 舊引擎（Azure，`zh-TW`） | 0.8～1.8 秒 | **繁體**；女聲的人名、英文大多對，男聲較差（例如 `massabrant`、`Empty install`）；「練鼓」聽成「練骨」 |
| SenseVoice-Small（funasr） | 0.6～1.1 秒 | 中文對；簡體；英文明顯較差，男聲常錯 |
| Whisper small int8，不給 prompt | 約 3.1 秒（調整執行緒後） | 中文對；大多是繁體；人名錯，英文比 SenseVoice 好 |
| Whisper small int8，給 initial prompt | 約 3.1 秒 | 16 句幾乎全對，統一是繁體。但 prompt 放的正是測試用的詞，成績偏樂觀 |
| Qwen3-ASR 0.6B（ONNX int4，2 條執行緒） | 0.9～1.9 秒，跟音訊長度成正比 | 英文是本機模型中最好的，給 prompt 後 16 句只錯 1 句；簡體 |

- 常駐記憶體：Whisper small 約 570 MB，SenseVoice（含 torch）約 1.8 GB，Qwen3-ASR 0.6B 約 1.4～1.6 GB。
- HA Cloud STT v2 的 API 沒有熱詞或 prompt 欄位，夾在中文裡的英文人名只能靠後處理或換後端。

## 真人 6 句（2026-11-26，`samples/a/`）

省電 profile。prompt 是第一輪的那份（不含這 6 句的詞）。

| 後端 | 每句耗時 | 答對 | 錯在哪 |
|---|---|---|---|
| Whisper small＋prompt | 3.1～3.4 秒 | 6／6 | 繁體；標點怪（「﹑」「﹐」、句尾逗號） |
| Qwen3-ASR 0.6B（有無 prompt 相同） | 1.0～1.9 秒 | 5／6 | 「nora」寫成中文音譯；簡體 |
| Whisper small | 3.0～3.2 秒 | 4／6 | 重複的「測試一下」只剩一次；「火狐」聽成「虎虎」 |
| SenseVoice | 0.6～1.0 秒 | 4／6 | 「TG」→「T区」、「Muse Score」→「musco」；簡體 |
| HA 舊引擎 | 1.1～1.9 秒 | 4／6 | 「火狐」→「火湖」、「Muse Score」→「news score」 |

- 換成效能較高的 profile 後：Qwen3 0.5～0.9 秒、Whisper small＋prompt 1.5～1.7 秒。
- prompt 不只修正 prompt 裡有的詞：Whisper 加了 prompt 後，「火狐」與重複的句子也對了，可能是 prompt 讓它進入「台灣華語夾英文」的模式。
- prompt 的內容：Whisper 用「以下是台灣華語，常夾雜英文，例如 Kevin、Teams、Firefox、VS Code、npm install、PR、merge、master branch。」，Qwen3 只給後面的詞。Qwen3 改用 Whisper 那份完整句子，準度一樣，也不會因此輸出繁體；Qwen3 的 prompt 有沒有、怎麼寫都看不出差別。

## 停止錄音後的等待時間（2026-11-26，`--realtime`，效能較高的 profile，真人 6 句）

| 後端 | 停止後等待 | 備註 |
|---|---|---|
| **HA 舊引擎** | **0.2～0.4 秒** | daemon 邊收邊上傳，Azure 邊收邊辨識 |
| Qwen3-ASR 0.6B | 0.4～0.9 秒 | 收到 `audio-stop` 才開始算 |
| Whisper small＋prompt | 1.4～1.7 秒 | 同上 |

## Gemini，透過 HA 的 Google AI STT（2026-11-26）

API key 連結付費帳戶。HA 那邊的模型與 prompt 沒有調整。

| 測試 | 結果 |
|---|---|
| 真人 6 句（`--realtime`） | 4／6：「nora」寫成中文音譯、「火狐」聽成「虎虎」；**停止錄音後要等 1.5～2.7 秒** |
| TTS 16 句 | **15／16**：唯一錯的是男聲的「Teams」→「廳」；**「Kevin」兩個聲音都對**（目前唯一不靠 prompt 就聽對的後端） |

- 輸出是繁體。
- 有 LLM 特有的怪現象：字詞之間插空白（「今天 天氣 很好 ,」）、把 `npm install` 用反引號包起來、句尾用「?」。

## Gemini API 直接使用（2026-11-26）

**實驗**（Python 一次性腳本，付費層的 key；真人 6 句與 TTS 16 句，共 22 句；網路有時不穩，時間僅供參考）：

| 方式 | 停止後等待 | 結果 |
|---|---|---|
| transcribe-live（`cmn-Hant-TW`） | 0.22～0.38 秒（建立連線約 0.2 秒） | **繁體**；講話時有部分結果。會**改寫用詞**：「打開」一律變「開啟」；「nora」被吃掉；「火狐」→「虎符」 |
| ＋熱詞 | 同上 | 「火狐」→「Firefox」（意思對、字面不對） |
| ＋SMART 模式 | 同上 | 「Nora」對了；重複的句子被刪成一次 |
| ＋系統指令 | 同上 | 接受但沒有效果 |
| transcribe（一般 API）＋熱詞 | 約 2 秒 | 只有「開啟」「Firefox」兩種改寫；不接受系統指令 |
| flash-lite＋簡短 prompt＋熱詞 | 1.1～1.5 秒 | 保留「打開」，但被熱詞誤導：「TG」→「Teams」、「Muse Score」→「Microsoft Store」 |
| flash-lite＋launcher 語境 prompt | 1.0～1.6 秒 | 15／22：指令句幾乎全對，一般句子差（「nora 你有空嗎」聽錯、「Kevin」寫成中文音譯、「練骨」） |
| flash-lite＋**聽寫語境 prompt** | 1.0～1.7 秒 | **18／22**：一般句子變好，指令句沒有變差；「火狐」仍錯（→「Hulu」）；**「我要練鼓了」→「我要下班了」** |

- **熱詞清單對 flash-lite 有害**：會把聽起來不像的詞硬套成清單裡的詞。給語境比給熱詞有用。
- **語境會影響結果**：launcher 語境把一般句子帶偏，但通用的聽寫語境沒有讓指令句變差。這批樣本還看不出需要依情境切換 prompt。聽寫 prompt 的規則 3（英文名字不要音譯）是看了測試結果才加的，成績可能偏樂觀。
- **LLM 會流暢地編造**（「練鼓」→「下班了」），錯法比傳統語音辨識的同音字更難察覺。
- `thinking_level: minimal` 跟不設，準度差不多。
- 一般 API 曾碰到一次 429。

**做成 daemon 之後**（真人 6 句、TTS 16 句，`--realtime`）：`gemini-live` 停止後 0.26～0.38 秒，4／6、14／16（「打開→開啟」這類同義改寫算對）；`gemini` 1.0～1.85 秒，5／6、13／16。與實驗一致。

## 第二輪（2026-11-27，延遲放寬之後）

為什麼測這輪見 `INTENT.md` 的「延遲的優先度」。接電源；每種設定只跑一次（Gemini 3.8-flash 跑兩次）。雲端每句之間隔 4～8 秒，全程沒碰到 429。

### 噪音過濾（wyoming-faster-whisper 的 Silero VAD）

目前接得到的後端都不會主動降噪。用 Whisper small int8（不給 prompt）測：

| 設定 | 沒講話的 5 段 | 真人 6 句 | TTS 16 句 |
|---|---|---|---|
| 不開（現在的 unit） | 粉紅、低頻噪音都冒出「字幕by索兰娅」 | 4／6 | — |
| `--vad-filter` | 全部是空字串（0.03 秒就回來） | 4／6（對錯的句子不同） | 跟不開完全一樣 |
| `--vad-clip` | 跟不開一樣 | 3／6（多一個「夜市」→「UAS」） | 少數幾句有變，有好有壞 |

- 真實環境的噪音（鍵盤、旁人講話）還沒測；旁人講話 VAD 本來就會放行。
- 真正的降噪（RNNoise 之類）沒有測：一般經驗是現在的 ASR 模型本來就用含噪音的資料訓練，降噪留下的失真反而可能讓錯字變多。

### Gemini 的大模型

`daemon gemini`，內建聽寫 prompt，換 `--gemini-model`。前兩輪 3.8-flash 跟下載大模型的權重同時跑（網路滿載），下表的時間是網路空閒時重測的。

| 模型 | 答對 | 每句耗時（中位數，最快～最慢） | 錯在哪 |
|---|---|---|---|
| **`gemini-3.8-flash`（思考程度不設）** | **22／22（兩輪都是）** | **3.3 秒**（2.5～4.3）；網路滿載時 4.7 秒 | 沒有錯；「火狐」「nora」「Kevin」「練鼓」都對，「喔」也保留 |
| `gemini-3.8-flash`＋`low` | 21／22（兩輪都是） | 2.6 秒（1.8～6.1） | **兩輪都把「打開火狐」聽成「打開虎狐」** |
| `gemini-3.1-pro-preview` | 19／22 | 6.5～10.4 秒（最慢 20.8，網路滿載時） | 「練鼓」→「煉蠱」、吃掉「喔」 |
| `gemini-3.5-flash-lite` | 14／22、13／22（第一輪是 18／22） | 1.1 秒（0.9～2.2） | 「nora 你有空嗎」→「NORA 是你嗎」、「火狐」→「虎虎」、「練鼓」→「練股」、「npm」→「pnpm」 |

- flash-lite 的 1.1 秒大約是網路加 API 的底線，所以 3.8-flash 本身大約多花 2 秒。
- 3.8-flash 關閉思考跟 `low` 看不出差別。
- Pro 沒有比較好：更慢、波動大，還出現 LLM 式的流暢編造。

### 本地的大模型

同一個 venv，不給 prompt，`--cpu-threads 2`；同一時段重跑 Qwen3-ASR 0.6B 當基準。

| 模型 | 真人 6 句 | TTS 16 句 | 每句耗時（中位數） | 常駐記憶體 | 沒講話的 5 段 |
|---|---|---|---|---|---|
| Qwen3-ASR 0.6B（基準） | 5／6 | 11／16 | 0.6 秒 | 1.3～1.6 GB | 全部輸出「嗯」；數位靜音時「嗯，」重複一百多次 |
| Qwen3-ASR 1.7B（`andrewleech/qwen3-asr-1.7b-onnx` 的 int4） | 4／6 | 13／16 | 1.5 秒 | **約 4.7 GB** | 全部輸出一個「嗯」或「啊」 |
| Breeze-ASR-25（`phate334/Breeze-ASR-25-int8-CT2`） | 3／6 | 13／16 | **8.7 秒** | 約 3.2 GB | 「謝謝觀看」「請不吝點贊訂閱……」 |

- Qwen3-ASR 1.7B：英文混說好一些（「PR merge 到 master branch」），但「火狐」→「火炉」，「Teams」→「听」、「Kevin」聽錯跟 0.6B 一樣錯；輸出簡體。下載 int4 那組檔案約 4.1 GB。
- Breeze-ASR-25：直接輸出繁體，英文名字很好（「Nora」「Kevin」「Firefox」），但重複的「測試一下」被吃掉一次、「火狐」→「火壺」、「Muse Score」→「music score」；比 Gemini 3.8-flash 還慢一倍；噪音幻想跟 Whisper small 一樣。
- 兩種家族幻想的形式不同：Qwen3 對噪音吐出語助詞，Whisper 系（small、Breeze）編出影片字幕的句子。

### 小結

在「本地記憶體 5 GB 以內、延遲可以放寬」的條件下，本地沒有找到明顯更好的模型，本地仍以 Whisper small＋prompt（繁體）或 Qwen3-ASR 0.6B（快、簡體）為主；準度最好的是雲端的 `gemini-3.8-flash`，代價是停止錄音後約 3 秒。
