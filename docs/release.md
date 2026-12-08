# 打包、發版與公開快照

怎麼打包、發版、整理公開版。為什麼這樣做見 `INTENT.md`「打包與公開」。發版流程和套件庫是作者自己的；其他人自己建置或重新打包（`README.md`）。

## Debian 套件

- `debian/` 建置 `rtfs-voice-input` 這個 deb：native、`Architecture: amd64`。
- Go 由建置環境提供，不在 Build-Depends（`go.mod` 要求的版本比 Debian 內建的新）。`debian/rules` 用 `CGO_ENABLED=0` 編成靜態執行檔，版本號取自 `debian/changelog`，用 `-X main.version` 帶進去；握手時比對的就是它。
- 本機建置：`dpkg-buildpackage -us -uc -b`（需要 `debhelper` 和 Go），deb 在上一層目錄。測試在建置時跑，`DEB_BUILD_OPTIONS=nocheck` 可以跳過。
- 安裝的檔案：
  - `/usr/bin/rtfs-voice-input`
  - `dist/systemd/*.service` → `/usr/lib/systemd/user/`。**一個都不 enable**：`debian/rules` 關掉了 `dh_installsystemduser`（它預設會替所有使用者 enable）。新增後端時把 unit 放進 `dist/systemd/` 就會被裝進去。
  - 文件：`README.md`、`docs/postprocess.md`、`docs/log.md`、`docs/backends/`（`debian/docs`）。
  - `THIRD-PARTY-LICENSES`：建置時由 `script/third-party-licenses` 收集連結進執行檔的 Go module（與 Go 標準函式庫）的授權全文，依賴換了不用手動改。
- Depends 只有 `pipewire-bin`（錄音用 `pw-record`）。後端需要的東西（venv、模型、opencc）由使用者自己裝，不列進相依。
- 授權 MIT（`LICENSE`、`debian/copyright`）。

## 發版（作者自己的）

- 推 `v<數字>[.<數字>…]` 的 tag 會執行 `.forgejo/workflows/release.yml`：用 `actions/setup-go` 依 `go.mod` 裝 Go，跑 `golangci-lint`，依 tag 重新產生 `debian/changelog`（repo 裡的只是本機建置用的佔位），打包（含測試），上傳到作者 Forgejo 的 Debian 套件庫（`trixie/main`）。
- `golangci-lint` 的版本寫死在 workflow 裡，跟開發機一致，升級時一起改。
- 推 tag 之後不用盯 CI，有問題使用者會說。

## 公開快照（作者自己的）

這個 repo 保留完整歷史、不公開；公開的是另一個 git repo，每個公開的版本一個 squash commit，分兩步，中間一定要人工審查。流程跟 `../rtfs` 相同（`script/publish-snapshot` 是從 rtfs 的複製過來改的，兩邊的流程改了要一起改）。

1. `script/publish-snapshot prepare [DIR] [--ref vX.Y.Z]`：把 tag 的檔案（扣掉腳本裡 `EXCLUDE` 列的：`.claude/`、`.rmi-work/`、`.forgejo/`、腳本本身）放進公開 repo、stage，寫出審查報告 `DIR/.git/rtfs-voice-input-snapshot/review.md`：差異統計，加上新增的行裡用 regex 抓到的 email、IP、家目錄路徑、私人網域、像 token／金鑰的字串。Go module 路徑、`127.0.0.1`、`go.sum` 不算。
2. 人工審查（使用者，可以找 Claude 一起）：報告、staged 的 diff，以及 regex 看不到的東西：個人生活、機器的資安細節、別人的資料、`docs/benchmarks.md` 的測試句子。
3. 審查完才 `script/publish-snapshot commit [DIR]`：staged 的內容跟 prepare 時不一樣就拒絕；commit「rtfs-voice-input <tag>」並打同名 tag。

規則：

- 不能跳過或自動化審查；不幫使用者 push。
- 有問題就回這個 repo 修好、打新 tag，不要直接改公開的 tree。
- 記錄審查拿掉了什麼時，不要寫出拿掉的內容本身，不然又洩漏一次。
- 公開 repo 預設在 `.rmi-work/public-repo`：被 `.rmi-work/.gitignore` 忽略、不進快照。**不要在這裡執行 `git clean -X`／`-x`**，會連公開 repo 一起刪掉。
- 公開的內容：`EXCLUDE` 以外的全部，包括 `INTENT.md`、`docs/`、`memories/`。
