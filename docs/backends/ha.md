# 後端：Home Assistant

`rtfs-voice-input daemon ha` 把音訊轉給 Home Assistant 的語音辨識（STT entity），用 HA 的 REST API `POST /api/stt/<entity>`，音訊邊錄邊上傳。HA 那邊用哪個引擎，就是哪個引擎：

| HA 的 STT entity | 實測（`docs/benchmarks.md`） |
|---|---|
| HA Cloud（舊引擎，Azure） | 停止錄音後約 0.2～0.4 秒（邊收邊辨識）；直接輸出繁體；app 名稱是弱點（「火狐」→「火湖」） |
| HA Cloud（Labs 的 STT v2） | 只認 `zh`，輸出簡體；**自己判斷講完**，講到一半停頓可能被提前結束 |
| Google AI STT（Google Generative AI 整合，Gemini） | 停止錄音後 1.5～2.7 秒（HA 收完整段才送）；人名強；有 LLM 的怪現象（字間空白、反引號） |

HA Cloud 的兩個引擎是同一個 entity，由 HA 的 Labs 設定決定用哪個（`stt_v2` 開著時，語言對得上就走 v2），沒辦法每次請求自己選。

**限制**：HA 的 STT API 沒有熱詞或 prompt，CLI 送來的熱詞會被忽略；音訊會經過 HA，再到 HA 用的雲端服務（Nabu Casa、Azure、Google……）。HA 網址可以是 Nabu Casa 的遠端網址，出門在外也能用。

## 1. Token 與 entity

1. 在 HA 建立 long-lived access token：左下角使用者名稱 → 安全性 → 長期存取權杖 → 建立。
2. 找 STT entity 的 id：開發者工具 → 狀態，搜尋 `stt.`。HA Cloud 新安裝是 `stt.home_assistant_link`，舊安裝沿用 `stt.home_assistant_cloud`。設定好 token 之後，也可以用 `python3 -I script/ha_api.py` 列出 HA 上所有的 STT／TTS entity。
3. 寫進設定檔（token 不能放命令列）：

```sh
mkdir -p ~/.config/rtfs-voice-input
cat >> ~/.config/rtfs-voice-input/config.yaml <<'EOF'
ha-url: https://homeassistant.local:8123
ha-token: <long-lived access token>
ha-entity: stt.home_assistant_cloud
EOF
chmod 600 ~/.config/rtfs-voice-input/config.yaml
```

token 也可以用環境變數 `RTFS_VOICE_INPUT_HA_TOKEN`。

## 2. 安裝並啟用 unit

deb 已經把 unit 裝在 `/usr/lib/systemd/user/`（預設不啟用），直接啟用：

```sh
systemctl --user enable --now rtfs-voice-input-ha.service
```

沒有用 deb、從原始碼安裝時，unit 不在 `/usr/lib/systemd/user/`：把 `dist/systemd/` 裡要用的 `.service` 複製到 `~/.config/systemd/user/`，再 `systemctl --user daemon-reload`。unit 的 `ExecStart` 是 `/usr/bin/rtfs-voice-input`，自己 build 的執行檔放在別處時，要覆寫路徑：

```sh
systemctl --user edit rtfs-voice-input-ha.service
# 在編輯器裡加上：
# [Service]
# ExecStart=
# ExecStart=%h/.local/bin/rtfs-voice-input daemon ha
```

換後端的方式跟其他後端一樣：先 `systemctl --user disable --now` 目前的 `.service`，再啟用另一個。所有後端都綁 `tcp://127.0.0.1:10300`，同時只能啟用一個。

## 3. 確認

```sh
(sleep 4; echo stop; sleep 5) | rtfs-voice-input listen      # 講 4 秒
journalctl --user -u rtfs-voice-input-ha -f
python3 -I script/bench.py --realtime rtfs-voice-input tcp://127.0.0.1:10300 ~/.local/share/rtfs-voice-input/samples/a
```

手動執行（不經過 systemd，例如測另一個 entity）：

```sh
RTFS_VOICE_INPUT_HA_ENTITY=stt.google_ai_stt rtfs-voice-input daemon ha --uri tcp://127.0.0.1:10325 --debug
```

## 4. 設定

設定寫在 `config.yaml`（key 跟參數同名），或用 `systemctl --user edit` 覆寫 `ExecStart`。改完要重啟：`systemctl --user restart rtfs-voice-input-ha.service`。

| 設定 | 預設 | 說明 |
|---|---|---|
| `ha-url` | 無（必填） | HA 的網址，不含 `/api` |
| `ha-token` | 無（必填） | 只能放設定檔或環境變數 |
| `ha-entity` | 無（必填） | STT entity id |
| `ha-language` | `zh-TW` | CLI 沒指定語言時使用。HA Cloud 舊引擎要帶地區（`zh-TW`），沒有 `zh-Hant` |
| `ha-vad` | `false` | 宣告 HA 那端的引擎會自己判斷講完，讓 `listen --vad` 可以用。**只在確定用的是 HA Cloud STT v2 時才開**：舊引擎不會提早結束，開了的話 VAD 模式會一直錄 |

`--debug` 會在 log 裡記下辨識結果（預設不記，因為是使用者說的話）。

## 5. 移除

```sh
systemctl --user disable --now rtfs-voice-input-ha.service
rm ~/.config/systemd/user/rtfs-voice-input-ha.service    # 從原始碼安裝、複製過 unit 的話
rm -r ~/.config/systemd/user/rtfs-voice-input-ha.service.d    # 有覆寫過的話
```

再把 `config.yaml` 裡的 `ha-*` 刪掉，並到 HA 撤銷 token。
