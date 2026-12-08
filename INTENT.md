# rtfs-voice-input：專案意圖

這份文件記錄本專案要做什麼、每個決定為什麼這樣定、靠的是什麼前提，以及還沒決定的事。寫的是現況，改了就改寫，歷史看 git。約定本身、安裝說明、查證與實測數據在 `docs/`，這裡只留連結。除了「待決定」，以下都是目前的決定。

## 目標

給 rtfs（`../rtfs`，自製 QuickShell／niri 桌面 shell）用的語音輸入。預期會大量使用：在 rtfs 裡用講的輸入文字，送到目前的視窗或 launcher。中英混說要準（例如「打開 teams」「我要練鼓了」）。

## 定位

- **與 rtfs 緊密結合，不做通用元件。** 本來就是為了 rtfs 才做；拿掉「可替換的觸發／輸出／提示」這類抽象，可以省下許多不必要的考量。想獨立拿去別處用的人自己想辦法。
- **工作切成兩邊：**
  - **rtfs 那一側**（程式放在 rtfs repo 裡）：UI 與 UX（怎麼開始、怎麼結束、顯示什麼）、設定、把文字送出去。具體怎麼做由 rtfs 決定，記在 rtfs 那邊（`../rtfs/INTENT.md`「語音輸入」、`../rtfs/docs/components/voice.md`），本專案不寫。
  - **本專案**：錄音與辨識。負責錄音、VAD、模型、後處理、紀錄。
- 模型不放進 rtfs，理由跟 `../rtfs-ai-launcher` 獨立出去一樣：不讓 shell 被 Python／ML 依賴拖累。
- 跟 rtfs 一樣出 deb，也會整理公開版：不提供任何保證，但留下 AI 記憶與指引，讓別人自行客製化。做法見「打包與公開」。
- **模型選擇放到最後才決定**，屬於本專案內部的實作細節；換模型不應該影響 rtfs 那一側。

## 分工：觸發歸 rtfs，錄音歸本專案

- **觸發在 rtfs**：使用者是在 rtfs 的 UI 裡開始、結束錄音；只有 rtfs 知道結果要送去哪裡（launcher 或一般視窗），顯示狀態也是 rtfs 的事。
- **錄音在本專案**：跟聲音有關的處理都在這邊。
  - VAD（偵測講完自動停）要即時分析音訊，QML 做不到。
  - 邊錄邊辨識需要拿得到音訊串流，而不是錄完的檔案。
  - 取樣率、聲道是模型的需求，換模型時不該要改 rtfs。
  - wav 本來就是要保存的紀錄。
  - 開始錄音本身就是預熱模型的時機，不需要另外的 `prepare`。

## rtfs 與本專案之間的介面

介面是一支長時間執行的指令 `listen`，加上查狀態用的 `status`；rtfs 不直接連 daemon。約定本身寫在 `docs/rtfs-interface.md`；用到的 QuickShell 事實見 `docs/research/quickshell-niri.md`。

- **為什麼用指令**：跟 rtfs 其他元件的寫法一致。`Privacy.qml` 就是同樣的模式（常駐 helper，stdin 收指令，stdout 用 `SplitParser` 逐行讀 JSON）。啟動後端、重連、逾時都留在本專案處理（QuickShell 的 `Socket` 斷線後不會自己重連）。在終端機也能直接測試。
- **結束錄音的兩種情況**：rtfs 決定結束時寫 `stop`；VAD 模式由本專案判斷講完。rtfs 不用分辨是哪一種，只要等 `done`。
- **EOF 視同 cancel**：shell 當掉或 reload 時 stdin 會自動關閉，錄音跟著停止，麥克風不會被沒人管的程式一直開著。只在錄音中才這樣：`stop` 之後麥克風已關，EOF 就只是繼續等結果，這樣在終端機用 `(sleep 2; echo stop) | rtfs-voice-input listen` 也能測。
- **不依賴 `Process.signal(int)`**：這個方法存在，但 rtfs 沒用過、行為未驗證；用 stdin 就夠了。
- **輸出用 JSON 加 `id`**：讓日後的 `feedback` 對得上是哪一筆；用 JSON 是為了加欄位時不必兩個 repo 一起改。原始辨識結果等只有本專案需要的東西留在紀錄裡，不傳給 rtfs。
- **只加不改**：要給 rtfs 更多資訊時（例如串流後端的 `partial`）都是加事件或欄位，不破壞現有介面。
- **`status`**：rtfs 需要一個極便宜的方式，在開始錄音之前就知道語音功能能不能用、能不能用 VAD 模式，好決定 UI 怎麼呈現。
  - 只做 `listen` 開頭的那段握手就結束，不錄音、不會讓後端開始準備（實測本機一次約 5 ms）。
  - **連不上也是 exit 0**：對 rtfs 來說那是一種狀態，不是執行失敗。
  - 叫 `ok` 而不是「連得上」：版本不符（升級後 daemon 沒重啟）時連得上但不能用。
  - 只代表 daemon 能用，不檢查後端（HA 離線、Gemini 額度用完要到 `listen` 才知道）：要檢查後端就不可能便宜。
- **其他子指令**：`feedback ID TEXT`（還沒做）讓訓練資料有正確答案；`transcribe FILE` 只是測試用，不算介面的一部分。

## 本專案的結構：CLI → daemon → ML 後端

```
rtfs ──listen──▶ CLI ──Wyoming 子集──▶ daemon（每種後端一個）──▶ ML 後端
                 │                      │
                 錄音、後處理、紀錄           常駐（systemd user unit）、
                                            管理 ML 後端、轉成後端的協定
```

### 後端有兩類

- **自己硬幹的版本**：Python 或 Go／Rust，針對個人使用最佳化，可能是某個開源模型的微調版本，加上客製化與約束。
- **現成的開源方案**：大多提供 OpenAI 相容 API；有些本身就講 Wyoming（例如 wyoming-faster-whisper），CLI 可以直接連，不必另寫 daemon；有些需要特殊協定（例如串流轉譯）。各家的差異見 `docs/research/streaming-servers.md`。
- **也可以是 Home Assistant**：HA Cloud 的語音辨識當雲端備案，出門在外也能透過 Nabu Casa 的遠端網址使用；取捨是網路延遲、音訊經過 Nabu Casa 與雲端服務商，以及大量聽寫是否有使用限制（未查）。

### 各層職責

- **CLI（`rtfs-voice-input`）**：所有後端都一樣的工作：錄音、後處理、紀錄。不負責拉起 daemon：連不到就直接失敗，在 stderr 提示可能還沒啟用任何 daemon（rtfs 會顯示給使用者）。
  - `pw-record` 自己結束（不是我們叫它停的）視為失敗：不把半截錄音送去辨識。
- **daemon**：每種後端一個，等於「可抽換的 adapter 程序」；對 CLI 講 Wyoming 子集，對後端講後端自己的協定。用哪個由啟用哪個 systemd unit 決定（見「daemon 的啟用方式」）。
  - **daemon 本身常駐、不退出**：它很輕。實務上不會有「這次用 whisper、下次用 breeze」的情境，所以不必為頻繁切換後端設計。
  - **ML 後端要不要閒置退出，由各 daemon 決定**：考量是冷啟動延遲（預期大量使用）對上記憶體與耗電（閒置程序若頻繁被喚醒，可用 `powertop` 量）。daemon 與後端同一個程序的硬幹版本不能整個退出，但可以卸載模型。
  - 自己硬幹的後端可以直接實作 Wyoming 子集，daemon 與後端就是同一個程序。
- **為什麼 adapter 要做成獨立程序，而不是 CLI 裡的模組**：`listen` 每講完一句話就結束，沒辦法管理後端的生命週期（例如替後端計算閒置時間）；常駐的 daemon 才有地方放。另外，CLI 永遠只講一種協定，各種後端的差異關在各自的 daemon 裡。

### 錄音不等後端

rtfs 一要求就要開始收音，任何跟後端有關的準備都不能擋在錄音前面，否則開頭的字會被吃掉，或使用者要等「可以講了」。

- CLI 連上 daemon 只做本機的握手（約 9 ms）就開始錄音；`recording` 事件在讀到第一段音訊時才送（`pw-record` 啟動到有音訊約 0.2 秒），rtfs 看到才顯示「錄音中」。
- daemon 啟動或喚醒後端、建立 API 連線都與錄音並行，音訊先暫存或直接串流進去。`internal/daemon` 的 `Backend.Start` 不能阻塞，就是為了這個。
- 要很久才能就緒的後端（例如要載入模型），在 daemon 啟動時先準備，或在 `audio-start` 時開始準備並暫存音訊；不能讓 CLI 在握手時等。

### 本專案的協定：Wyoming 子集

CLI 與 daemon 之間採用 [Wyoming](https://github.com/OHF-Voice/wyoming) 協定的子集。約定本身寫在 `docs/daemon-protocol.md`。

- **Wyoming 是什麼**：Rhasspy 作者設計、Home Assistant 語音功能採用的協定，用途是把語音助理拆成可替換、可分散在不同機器的服務，正好是 daemon 層要解決的問題；我們只用語音辨識那一塊。
- **為什麼採用**：不必自己設計協定；現成的 Wyoming 語音辨識 server 不必寫 daemon 就能直接接；串流部分結果、VAD 事件、能力宣告都已經有了。
- **只採用子集，並寫明依據的版本（1.12 的語意）**：Wyoming 由 Home Assistant 的需求主導，改過語意（1.11 的 `transcript-chunk`），文件也不完全跟實作同步。之後改版我們不一定要跟；真的分歧太多，就等於有了一份從 Wyoming 分支出來的自有協定。
- **握手檢查版本**：例如升級 deb 後 daemon 還是舊的。對不上時 CLI 直接報錯，提示重啟服務，不自動切換。
- **做成串流形狀**：吃整個檔案的 daemon 自己把音訊累積起來，收到 `audio-stop` 才送出，等於串流的特例。這樣串流後端不用另開一套流程。
- **擴充**：需要 Wyoming 沒有的東西時，放在 `data` 的額外欄位，不認得的一方忽略即可，別人的 server 照樣能接。

#### VAD 由 daemon 負責

- 只有 daemon 自己會判斷講完時才提供 VAD 模式；rtfs 要求 VAD 但 daemon 不支援時直接報錯。CLI 不做 VAD：使用者自己結束錄音就能用，真的需要再說。
- **VAD 資訊要一路傳到 CLI 與 rtfs**：讓 CLI／rtfs 有辦法做更好的 UX（例如自動 fallback、切換模式、顯示警示或明確失敗）；具體做哪些 UX 見「待決定」。
  - **能力分三種**（`never`／`optional`／`always`），不只「會不會自己判斷講完」：`always` 的後端（例如 HA 的 STT v2）在 rtfs 還沒寫 `stop` 時就可能結束，rtfs 得知道。Wyoming 的 `requires_external_vad` 分不出後兩種，所以自己加欄位，同時照它設好 `requires_external_vad`，別人的 client 也看得懂。
  - **別人的 server 沒有我們的欄位**：`requires_external_vad` 明確寫 false 的當成 `always`。理由：Wyoming 沒有「要求它開 VAD」的標準管道，會自己判斷講完的 server 通常是固定開著（例如開了 `--vad-endpointing` 的 wyoming-faster-whisper）。
  - 還沒有 `optional` 的 daemon（Gemini Live 可以改成這種），「怎麼要求它開 VAD」等第一個出現時再定。
  - **執行中**也要傳：這次錄音是怎麼結束的、有沒有開始說話。
  - daemon 怎麼得知這些（設定、向後端查詢）是各 daemon 的實作細節，不排除只能靠設定。

#### 語系由 rtfs 傳，代碼由 daemon 轉換

- **rtfs 每次辨識都可以傳語系**（`--language`）：目的是讓語系能隨情境切換（面板上選、跟著 rtfs 的設定，或偶爾借別人用），不用改 daemon 設定、重啟服務。只傳一個「主要說的語言」；夾雜英文是常態，交給後端的預設與 prompt，不寫進代碼。要一次指定多個語言，等有需要再加欄位。
- **rtfs 只傳 BCP-47，各 daemon 自己換成後端要的代碼**（例如 Gemini Live 要 `cmn-Hant-TW`）。換後端時 rtfs 不用改。不是我們寫的 server 原樣收到代碼；wyoming-faster-whisper 會自己換成模型認得的（見 `docs/backends/wyoming-faster-whisper.md`）。
- **跟語系有關的東西都是設定，不寫死在程式裡**：後端代碼的對應表、prompt、後處理步驟，都是「語系 → 值」的設定，程式只內建作者用的台灣華語，加上不分語言的備案（例如通用 prompt 帶入語系、要求不要翻譯）。
  - **目的**：其他語言的使用者改 `config.yaml`、放一個 prompt 檔就能用，不用請 AI 助理改程式。
  - **前提**：作者的需求（台灣華語夾英文）已經涵蓋大部分情境，其他語言的差異可以整理成對應表。這時讓每個人去改「其實可以是設定值」的程式就本末倒置；「寫清楚改哪裡，讓 AI 助理客製化」留給設定表達不了的部分（例如接新的後端）。
- **比對規則全專案共用一套**（RFC 4647 的 lookup：完整代碼 → 從結尾一段一段去掉，不分大小寫）：跟上游 wyoming-faster-whisper 的做法一致，使用者只要學一次。規則寫在 `docs/daemon-protocol.md`。

#### rtfs 提供 intent

從 flash-lite＋prompt 的實驗得到的想法（見 `docs/benchmarks.md`「Gemini API 直接使用」）：語境會影響辨識結果，所以 rtfs 告訴本專案「使用者現在在做什麼」，各 daemon 自己決定怎麼用。

- 吃 prompt 的後端：intent 對應一份 prompt。吃熱詞的後端：intent 對應一組熱詞（例如 launcher 用 app 名稱，聊天用人名；熱詞放錯場合會誤導模型，依情境切換剛好避開）。都不吃的後端：忽略。
- rtfs 只描述情境，不需要知道後端是什麼，跟語言代碼的原則一致。
- **固定幾種，但不鎖死**：intent 是開放的字串；daemon 的設定是「intent → 檔案」，找不到對應的就用 `default`。要加新的 intent，只要 rtfs 送出去、放一個檔案，daemon 不用改程式。
- 種類越少越好（例如只有 `launcher` 與預設），有實際需要再加：實驗中通用的聽寫 prompt 對指令句也不差，intent 能帶來多少好處還沒有證據，所以機制的成本要低。
- **由 rtfs 直接判斷 intent**，而不是送原始事實（目標、視窗的 app_id）再由 CLI 換算：最簡單。真的要為某個 app 調整時，再加 `--app-id` 之類的參數，只是加欄位。
- 放在 Wyoming `transcribe` 的標準欄位 `context`：別人的 server 會忽略，不用自創事件。
- **目前只有傳遞，還沒有 daemon 會用它**：等決定了有哪幾種 intent、各自的 prompt／熱詞時再做。到時候 prompt／熱詞用「語系 × intent」挑，找不到就退回那個語系的預設，跟「語系由 rtfs 傳」的設定方式一致。

### 位址：只用 TCP，預設 localhost

- **只支援 TCP**：Wyoming 文件寫的就是 TCP；機器只有自己一個使用者，Unix socket 的權限優點不重要；TCP 還能讓後端跑在別台機器（例如有 GPU 的桌機，或家裡 HA 主機上的 wyoming-faster-whisper）。
- **遠端 daemon 是實際會用的情境**：例如人在外面，透過網路使用 homelab 裡長期微調、只有那邊的顯卡跑得動的模型。所以 CLI 的逾時以遠端為準，不照本機的約 9 ms 縮短。
- **預設 `tcp://127.0.0.1:10300`**：只綁 localhost，不對外開放。埠號跟 wyoming-faster-whisper 的預設相同，它不用改設定就能直接接上。
- **同時比較兩個後端**（還沒做）：手動多開一個 daemon 在另一個位址，CLI 把同一段錄音也送給它；兩份結果都進紀錄，只回傳主要的那個給 rtfs。有助於挑模型。

### 實作語言

- **語言照各元件的需要選，Python 不是前提。**
- **純轉接的 daemon 適合 Go**：單一執行檔、deb 不需要額外依賴、閒置時幾乎不吃資源。
- **只有在 daemon 要在自己的程序裡載入模型、又得用 Python 的 ML 套件時才用 Python。** venv 怎麼建，寫第一個時再定；傾向 uv（有 lock 檔，可以釘住 Python 版本，Debian 升級大版本後不必重建）。
- **硬幹的後端**：Go、Rust、Python 都可以，看用什麼推論框架。
- **CLI 用 Go**：可以跟 Go 寫的 daemon 共用 Wyoming 的實作；單一執行檔、啟動快。

### Go 的實作慣例

規則本身在 `CLAUDE.md`，這裡記理由。

- **單一執行檔，用 cobra 分子指令**（daemon 也是子指令）：使用者習慣 cobra；deb 只裝一個檔；共用 `wyoming/`；CLI 與 daemon 必定同版，握手的版本檢查直接比對自己的版本即可。Python daemon 不受影響，仍是獨立程式。
- **設定用 viper**，每個 key 對應同名參數：一套規則涵蓋命令列、環境變數、設定檔，unit 與手動執行用同樣的寫法。密鑰不放命令列：命令列看得到（`ps`、unit 檔）。
- **stdout 只放 `listen` 的事件**：rtfs 逐行解析 stdout，混進別的東西就會壞。CLI 的錯誤是給人看的一行字，因為 rtfs 直接顯示給使用者；daemon 用 slog 給 journald。lint 禁止 `fmt.Print*`，避免不小心寫到 stdout。
- **daemon 的 `--debug` 才記辨識結果**：那是使用者說的話。

### 打包範圍

| 東西 | 放哪 | 理由 |
|---|---|---|
| CLI | deb | Go 單一執行檔，不需要額外依賴 |
| 我們自己寫的 daemon（Go 寫的是同一個執行檔的子指令；Python 程式碼）、後處理等 | deb | 跟 CLI 一起發版，內部協定才不會對不上 |
| Go／Rust 寫的硬幹後端執行檔 | deb | 同上 |
| Python 後端的 ML 執行環境（onnxruntime、torch、funasr……） | 家目錄下的 venv | 依賴因模型而異；torch 動輒好幾 GB、GPU 版本各不相同；PyPI 更新快，Debian 不見得有 |
| 模型檔（含微調後的權重） | 家目錄（例如 `~/.local/share/rtfs-voice-input/models/`） | 幾百 MB 到幾 GB，而且由使用者選 |

- deb 提供程式碼和依賴清單（鎖定版本），venv 只提供執行環境：Python daemon 用 venv 裡的 python 執行 deb 裡的程式。
- 每個後端的安裝說明放在 `docs/backends/`，一個後端一份，不附自動安裝：預期多數人會請 AI 代理照文件處理，手動的人照著做也夠用。
- 代價：安裝要好幾步（deb、daemon 需要的東西、啟用 unit），需要網路；Python daemon 的 venv 若跟系統 Python 綁在一起，Debian 升級大版本後可能要重建。

### daemon 的啟用方式

- **每種 daemon 各自帶一個 systemd user unit（`.service`，登入時啟動）**，deb 全部安裝，但**預設都不 enable**：啟用前得先依那個 daemon 的需求安裝套件、下載權重，所以留給使用者手動啟用。
- **不用 systemd socket activation**：daemon 常駐，它的好處都不成立。延後啟動只省登入到第一次說話之間的幾 MB 記憶體；重啟時替 daemon 接住連線，但 Go daemon 重啟只要幾十毫秒。不用的話每個後端只有一個 unit、程式只有一種取得 socket 的方式，查狀態也不會順便把 daemon 拉起來。
- **全部都綁同一個預設位址**：不修改的話，同時最多只會有一個 daemon 在跑，啟用哪個 unit 就是用哪個，不需要「選 daemon」的設定或分派程式。不小心同時啟用兩個時，第二個會因為位址已被佔用而啟動失敗，文件裡提醒一下就好。
- **我們自己的 daemon 一律照 `--uri` 自己 bind**：手動執行時換個位址就能跟 unit 啟動的那個並存（比較兩個後端、測試新後端時用）。
- **daemon 的參數怎麼給，由各 daemon 的實作決定，unit 不另訂規則**：我們自己的 Go daemon 照「Go 的實作慣例」用 viper，命令列參數、環境變數、設定檔都接，使用者挑順手的；現成 server 照它自己支援的方式（wyoming-faster-whisper 只有命令列參數，所以寫在 unit 的 `ExecStart`，要改就用 drop-in 覆寫）。

## 各 daemon 的取捨

### HA daemon

安裝與設定見 `docs/backends/ha.md`，HA API 的查證見 `docs/research/ha-stt-api.md`。

- **用 REST API，音訊邊收邊上傳**：HA 會邊收邊交給引擎，停止錄音後幾乎馬上有結果。
- **VAD 能力只靠 `ha-vad` 設定**：REST API 查不到引擎會不會自己判斷講完；唯一的管道是 assist pipeline，代價大（見待決定）。只在確定用的是 STT v2 時才開：舊引擎不會提早結束，開了的話 VAD 模式會一直錄。
- **HA 提早回結果時**（v2 判斷講完），daemon 立刻送出結果，CLI 收到就停止錄音，之後多送的音訊直接丟掉。
- **錄音中途停頓會不會被 v2 提前結束：先不處理**，真的遇到再說。

### Gemini daemon

安裝與設定見 `docs/backends/gemini.md`，API 的查證見 `docs/research/gemini-api.md`，實測見 `docs/benchmarks.md`。

- **兩個都做**（`gemini-live` 用專用串流模型、`gemini` 用一般 API 加 prompt）：方便測試、比對；做了不代表一定用，flash-lite 也可能更適合別人或別的情境。
- **`gemini-live` 每次辨識開一條新連線**：Live API 連線建立後不能改設定，每次新連線熱詞才能每次不同；建立連線約 0.2 秒，跟錄音並行，不增加等待。
- **`gemini` 預設用內建的聽寫 prompt，熱詞只當提示附在後面**：實測給語境比給熱詞清單有用，熱詞清單會讓模型硬套。
- **`gemini` 的 prompt 依語系挑，沒有對應的就用通用 prompt**（帶入語系，要求照說的語言逐字轉錄、不翻譯），而不是一律用台灣華語的：一般 API 是 LLM，拿台灣華語的 prompt 去聽別的語言，很可能翻譯或硬轉成中文。通用 prompt 準度沒實測，常用的語言建議自己放一份。
- **不重試**：互動使用不該讓人乾等；429 會在錯誤訊息裡寫明是額度上限。
- **`gemini` 的預設是 flash-lite**：3.8-flash 準很多，但停止錄音後要多等約 2 秒、比較貴；要準度時在設定加 `gemini-model: gemini-3.8-flash` 就能換，不用改程式。這個決定靠「延遲的優先度」，前提再變時要重看。
- 三個轉接型 daemon 共用 `internal/daemon` 的 Wyoming 流程，新的轉接型 daemon 只要實作後端那一段。

### wyoming-faster-whisper（現成 server）

安裝與設定見 `docs/backends/wyoming-faster-whisper.md`。

- **噪音過濾不開**：`--vad-filter` 只擋掉了合成噪音的幻想，真人與 TTS 的準度沒有有意義的改善（見 `docs/benchmarks.md` 第二輪）。真實環境的噪音還沒測，遇到再說。

## rtfs 那一側

- **UI／UX 不在本專案寫**：怎麼開始與結束錄音、顯示什麼、怎麼送出文字，都由 rtfs 決定，記在 rtfs 那邊。本專案的設計不依賴 rtfs 怎麼做 UI，只依賴 `docs/rtfs-interface.md` 的約定。
- **本專案要支援的使用方式**（不管 UI 長怎樣都成立）：由 rtfs 決定何時結束（`stop`）、由 daemon 判斷講完（VAD）、隨時取消；開始前查得到能不能用與能力（`status`）；告訴本專案使用情境（`--intent`）與語系（`--language`）。
- **後端的選擇屬於本專案**（啟用哪個 daemon unit），不放在 rtfs 的設定裡。
- **不在本專案記 rtfs 的待辦**：rtfs 要做什麼由 rtfs 自己決定、記在 rtfs 那邊；在本專案會進 git 的文件裡替它排工作是越權，也會跟 rtfs 的文件重複。約定有改動時，rtfs 從 `docs/rtfs-interface.md` 的 git 紀錄得知；本專案在改動的那次對話裡告訴使用者，由使用者帶去 rtfs 的 session。

## 本專案的其他考量

- **後處理（在 CLI）**：設定方法在 `docs/postprocess.md`，OpenCC 的查證在 `docs/research/opencc.md`。
  - **是一串可設定的步驟，不綁定某個工具**：步驟與順序寫在 `config.yaml`，換順序、拿掉、改替換表只要改設定。目的是試其他模型時，後處理能跟著調整，不必動 CLI 其他部分。
  - **前提**：要試的模型裡有不少輸出簡體（SenseVoice、Qwen3、Fun-ASR-Nano、HA STT v2），也有輸出繁體的（Whisper 加 prompt、Gemini），後處理要兩種都能處理。
  - **步驟可以限定語系**（`languages`，沒寫就是都執行）：rtfs 會傳不同語系，簡轉繁這類步驟套到日文會把漢字改壞。用「每步加條件」而不是「每個語系各一串」：只用一種語言的人設定不用動。這次沒有語系時（rtfs 不指定、交給後端預設），只執行明確寫了 `""` 的步驟。目的是讓每一步自己決定：有些只在確定是那個語系時才該執行（例如用輸出繁體的後端時，簡轉繁），有些在後端預設時也該執行（例如針對自己預設語系的糾錯）。不另設一個全域的「沒有語系時當成某語系」，那會把兩種步驟混在一起，寫在 `config.yaml` 的 `language` 也會蓋掉後端的預設。
  - **步驟只有兩種：`command`（呼叫外部指令）與 `replace`（自訂替換表）**。簡轉繁交給外部的 `opencc` 指令，不編進執行檔：它只對繁中使用者有用，不該讓每個人的執行檔、授權清單都帶著它；外部指令也比較有彈性，任何工具都能接。不另外做專用的 opencc 步驟，也不把 opencc 列進 deb 的相依：還在密集開發，先求簡單，需要時再調整。
  - **預設不做任何後處理**：預設要是呼叫 `opencc`，沒裝的人一開始用就會出錯；繁中的設定範例寫在 `docs/postprocess.md`。
  - **外部指令失敗時沿用原文**：找不到、exit 不為 0、逾時（預設 2 秒），這一步就照原文輸出，後面的步驟照跑，stderr 留一行警告。目的是說出來的話不會因為後處理壞掉而消失。只有設定寫錯時才在開始錄音前就失敗。
  - **接受的代價**：
    - 已經是繁體的句子也會被 opencc 轉，而 OpenCC 會把繁體改壞（干擾→幹擾、鄰里→鄰裡）；用輸出繁體的後端（Whisper 加 prompt、Gemini）時不要排 opencc，換後端時要記得改設定。
    - 每句、每個 `partial` 都要開一次程序。
  - **用 s2tw（只轉字），不用 s2twp（轉字加用詞）**：實測 s2twp 會把「打開」改成「開啟」，launcher 最常說的就是這種句子，也會把「項目」「文件」「程序」「菜單」改成台灣另有意思的詞。用詞的差異改由自訂替換表處理，只放確定要換的詞。這是設定範例的建議，不是程式的限制。
  - **用「台」不用「臺」**：使用者的偏好。OpenCC 轉出來是「臺」，設定範例在 opencc 後面用替換表改回來。
  - **自訂替換表**（專有名詞、app 名稱；HA 這類不吃熱詞的後端只能靠它）：排在簡轉繁後面時寫繁體。
  - `partial` 也做後處理，即時顯示的字才不會跟最後的結果不一樣。
- **CLI 自己的設定**：跟 rtfs 有關的（語言、要不要 VAD、intent）由 rtfs 呼叫 `listen` 時用參數傳入，設定項放在 rtfs 那邊。熱詞與替換表跟其他設定一樣放 `config.yaml`（viper，YAML 的清單與 map），不另訂檔案格式。
- **紀錄（在 CLI）**：格式與設定見 `docs/log.md`。
  - **目的**：保留原始 wav、辨識結果、後處理結果，供評估模型與日後微調 STT（見下一條），也供 `../rtfs-ai-launcher` 參考。
  - **預設關閉，用設定檔打開**：說過的每句話都會留在硬碟上，要使用者自己決定。只有全域開關，不讓 rtfs 每次指定：等 rtfs 那邊真的有「這句不要記」的情境，再用加欄位的方式擴充約定。
  - **放 `$XDG_DATA_HOME`，不放 `$XDG_STATE_HOME`**：XDG 的 state 是丟了也無妨的歷史，這些是丟了就沒有的訓練資料。
  - **wav 一句一檔，metadata 每月一個 JSONL，只往後加**：日後的答案（`feedback`、用更強的模型重新標註、整批審查）都是多加一行、以 `id` 對應，不改寫舊資料；兩個 `listen` 同時寫也不會互相覆蓋。用 `jq` 就能查；訓練時一定要另寫匯出腳本，所以不遷就特定訓練格式。
  - **存原始的東西，用哪個當答案留到訓練時決定**：同時記 `raw`（後處理前）與 `text`（送給 rtfs 的），也記 daemon 的名稱、版本、模型，換了老師或模型還分得出來。不記每一步後處理的中間結果，拿 `raw` 重跑就有。
  - **取消的不記，失敗的要記**：取消代表使用者不要這句話，而且多半還沒有結果；失敗的錄音日後可以重新辨識，不浪費。
  - **不自動刪除**：紀錄就是資料集。容量約每秒 32 KB，一天 100 句約 16 MB，需要時再加壓縮或清除。
  - **不拖慢 rtfs**：先送出 `done` 再寫紀錄；寫失敗只在 stderr 警告，辨識照常。
  - `done` 事件的 `id` 就是紀錄的 `id`，日後的 `feedback` 靠它對應。
- **微調本機的 STT 模型：想做，但沒有計畫也沒有時程**。
  - **目的**：
    - 補上使用者常被認錯的詞（口音、講話漏風）。
    - 省延遲和電量，並且能離線運作。
  - **做法的方向**：用雲端模型當老師，拿使用者自己的錄音訓練本機的小模型，跟 launcher「雲端當 teacher」的做法相同。
  - **前提**：使用者可能懶得回報 `feedback`。沒有修正過的答案，小模型頂多學到老師在這個口音上的程度。
  - **對紀錄的影響**：紀錄本身就是資料集，wav 要保留，日後才能用更強的模型重新標答案（見上一條）。
- 語音辨識的錯字也可以交給 launcher 記憶搜尋的模糊比對吸收。
- **硬體前提**：開發機是 fw12（i5-1334U、32 GB、Intel 內顯，沒有 NVIDIA），以 CPU 推論為主。
- **延遲的優先度：準度優先**：本地模型的常駐記憶體以 5 GB 為上限，雲端可以用比較慢的模型。延遲要放到多低還沒定。這是使用者的選擇；只拿延遲當第一考量的實測結果（`docs/benchmarks.md` 第一輪）要放在這個前提下看。
  - 靠這個前提的決定：`daemon gemini` 的預設模型。「錄音不等後端」講的是開始錄音的延遲，不受影響。

## 模型（最後才決定）

模型是本專案內部的實作細節，換模型不影響 rtfs，所以放到最後才定。候選與實測見 `docs/benchmarks.md`。

目前（2026-11-27 的實測）：在「本地記憶體 5 GB 以內、延遲可以放寬」的條件下，本地沒有找到明顯比 Whisper small＋prompt（繁體）或 Qwen3-ASR 0.6B（快、簡體）更好的；準度最好的是雲端的 `gemini-3.8-flash`。

- **Cool-Whisper 不試**：查證見 `docs/research/cool-whisper.md`。
  - 取不到：作者以隱私疑慮下架，權重要等作者手動核准，不知道還會不會核准。
  - 就算拿到也不太可能比較好：encoder 跟 Whisper large-v2 一樣大，短句在 CPU 上的耗時主要花在 encoder，推估跟已經測過的 Breeze-ASR-25 差不多（8.7 秒）；準度在 MediaTek 的比較表裡跟 Breeze 互有勝負，而 Breeze 已經測過、沒有比較好。
  - 前提：以 CPU 推論為主（見「本專案的其他考量」的硬體前提）。改用遠端 GPU 的 daemon 時，速度這一點不成立；權重如果重新公開，可以再評估。

## 打包與公開

做法見 `docs/release.md`。

- **能用就公開，不等個人化做完**：不做客製、不微調的話，從錄音到辨識、後處理、紀錄的流程已經完整，日常使用夠用。個人化（`feedback`、熱詞、intent 對應 prompt、微調）離目標還遠，但那是作者自己的需求，不影響別人拿去用。仍在開發中：設定檔與 daemon 協定還會改，VAD 的細節還沒定（見「待決定」），所以照樣是 as-is、不提供保證，README 最上面放 WIP 警示。
- **沒有公開的套件庫，跟 rtfs 一樣**：deb 只上傳到自己 Forgejo 的套件庫。公開的是原始碼快照，其他人自己建置或重新打包（deb、rpm……），或請 AI 代理幫忙。所以 `debian/` 只要滿足自己的機器就好，不照 Debian 正式發行的標準做。
- **Go module 路徑用自己的 remote**（`git.ronmi.tw/ronmi/rtfs-voice-input`），公開版的使用者自己改，跟 rtfs 一貫的原則相同。
- **公開快照跟 rtfs 一樣分兩步，中間一定要人工審查**：私人歷史和文件可能寫到機器的資安細節或個人生活，regex 抓不到這些。腳本從 rtfs 複製過來改，不抽成兩個專案共用的工具：它在 rtfs 是不公開的私人腳本，只有兩份。
- **deb 的內容**：靜態的 Go 執行檔（不依賴系統函式庫，CI 不必在 trixie 裡建置）、所有後端的 unit（一個都不 enable，見「daemon 的啟用方式」）、使用者會用到的文件。相依只有 `pipewire-bin`；後端需要的東西由使用者自己裝（見「打包範圍」）。
- **Go 依賴的授權在建置時自動收集**：靜態連結的 module 都要附授權，依賴會變，手寫的清單遲早會過時。
- **公開文件只有 `README.md` 是英文**，最上面放 WIP 警示；其他文件維持中文，等更穩定再說。`../rtfs` 的文件已經分成英文與中文，這裡暫時不跟。
- **授權 MIT**，跟 rtfs 一樣。
- **發版**：跟 rtfs 一樣，推 `v*` tag 由 Forgejo Actions 打包上傳；多跑 `golangci-lint`，因為它是本專案的規則（見 `CLAUDE.md`），不能只靠開發時記得跑。

## 待決定

- **語言代碼與 intent 的細節**：
  - 有哪幾種 intent，各自的 prompt／熱詞。
  - 驗證：`expected.tsv` 可加一欄 intent，才能比較「用對應的 prompt」與「一律用預設」。
- **VAD 資訊的細節**：
  - 執行中的欄位與事件名稱，例如 `recording` 加上這次會不會自己停、`transcribing` 加上結束原因、`voice-started` 對應的 `speaking` 事件。（握手時的能力已定。）
  - `listen --vad` 的語意：「一定要 VAD，否則失敗」（目前的行為），還是「優先用 VAD，不行就退回並告知」。看 rtfs 的 UI 需要哪一種。
  - 本專案要多提供哪些判斷：例如沒人說話時自動取消、提前結束時自動接續、依能力挑選 daemon（這項會推翻「啟用哪個 unit 就用哪個」）。UX 由 rtfs 決定；傾向需要分析音訊或後端的判斷放在本專案，rtfs 照事件決定怎麼呈現。
  - 已知的小問題：daemon 提前回結果時，CLI 會跳過 `transcribing` 直接送 `done`；rtfs 寫 `stop` 時程序可能已經結束（已寫進 `docs/rtfs-interface.md`）。
  - HA daemon 要不要改走 WebSocket 的 assist pipeline 來動態得知 VAD（見 `docs/research/ha-stt-api.md`），還是維持 REST 加 `ha-vad` 設定。
- **延遲要放到多低**（見「延遲的優先度」）。
- **聲紋辨識與去除別人的聲音**（可開關，偶爾借別人用時關掉）：目的是在吵雜、有人講話的環境提高準度。要先評估有沒有幫助才做；做的話是每次辨識多一個參數，跟 `--language` 一樣用加欄位的方式擴充約定。
