# 後處理的設定

辨識結果送給 rtfs 之前（`partial` 與 `done` 的 `text`），CLI 會依序執行設定檔裡 `postprocess` 列出的步驟。為什麼這樣設計見 `INTENT.md`「後處理」。

## 設定

寫在 `~/.config/rtfs-voice-input/config.yaml`。台灣華語、後端輸出簡體（Qwen3、HA STT v2）時的例子：

```yaml
postprocess:
  - type: command
    command: [opencc, -c, s2tw.json]   # 簡轉繁，只轉字、不轉用詞；要先 apt install opencc
  - type: replace
    pairs:
      - {from: 臺, to: 台}             # OpenCC 轉出來是「臺」
      - {from: 火爐, to: 火狐}
      - {from: T區, to: TG}
```

- **沒寫 `postprocess`（或寫 `[]`）**：不做任何後處理。
- 步驟照寫的順序執行。寫錯種類或參數時，`listen` 會在開始錄音前就失敗，原因寫在 stderr。
- 改完不用重啟任何服務，下一次 `listen` 就生效。

## 依語系挑步驟

每個步驟都可以加 `languages`，只在這次的語系對得上時執行；沒寫就是所有語系都執行。簡轉繁一定要限定，不然說日文時 s2tw 會把漢字改壞：

```yaml
language: zh-TW              # 選填：沒用 --language 時的語系，也會送給後端（rtfs 有傳就以 rtfs 為準）
postprocess:
  - type: command
    command: [opencc, -c, s2tw.json]
    languages: [zh-TW, ""]   # zh-TW，或這次沒有語系時；zh 會涵蓋 zh-TW、zh-CN……
  - type: replace
    languages: [zh]
    pairs:
      - {from: 火爐, to: 火狐}
```

- 比對規則：先找完整代碼，再從結尾一段一段去掉（`zh-Hant-TW` → `zh-Hant` → `zh`），不分大小寫。寫 `zh` 涵蓋所有中文，寫 `zh-TW` 就不包含 `zh-CN`。
- **這次沒有語系時**（沒傳 `--language`，設定檔也沒有 `language`，交給後端的預設），只有 `languages` 裡寫了 `""` 的步驟會執行，其他有寫 `languages` 的都不執行。`""` 只代表「沒有語系」，不涵蓋其他語系。
- 這次用不到的步驟寫錯了，一樣會在開始錄音前失敗。

## 步驟

### `command`

把文字從 stdin 送給外部指令，用它的 stdout 當結果（行尾的換行會去掉）。

- `command`：指令和參數，寫成清單，不經過 shell（要用管線就寫 `[sh, -c, "..."]`）。YAML 會把 `true`、`false`、數字之類的字當成別的型別，這種參數要加引號。
- `timeout`：選填，預設 `2s`。
- **失敗時保留原文**：找不到指令、exit 不為 0、逾時，這一步就照原文輸出，後面的步驟照跑，stderr 寫一行警告。說出來的話不會因為後處理壞掉而消失。
- 每句、每個 `partial` 都會執行一次，指令要夠快。

**簡轉繁用 opencc 的注意事項**：

- 用 `s2tw.json`（只轉字），不要用 `s2twp.json`：s2twp 會把「打開」改成「開啟」，「項目」「文件」「程序」「菜單」也會被改成台灣另有意思的詞（查證見 `docs/research/opencc.md`）。用詞的差異用 `replace` 處理。
- **後端已經輸出繁體時不要排 opencc**（Whisper 加 prompt、Gemini、HA Cloud 的舊引擎）：OpenCC 會把繁體改壞，例如「干擾」→「幹擾」、「鄰里長」→「鄰裡長」。換後端時記得一起改這裡。

### `replace`

自訂替換表，用來修正專有名詞、app 名稱，以及不吃熱詞的後端（例如 HA）常錯的詞。

- `pairs`：清單，每項是 `{from: 原字串, to: 改成}`。同一個位置有好幾條對得上時，寫在前面的優先。
- 排在簡轉繁後面時，`from` 要寫繁體（簡體的輸出已經轉過了）。
- 比對大小寫有差別。

## 試試看

```sh
rtfs-voice-input transcribe 某段錄音.wav
```

輸出的 `text` 就是後處理之後的結果。
