# 查證：OpenCC 的簡轉繁

做後處理時查的（2026-11-28，OpenCC 1.4.2：Python 套件 `opencc` 1.4.2 實際執行，字典讀 GitHub `BYVoid/OpenCC` 的 `ver.1.4.2` tag）。依這些結果做的決定在 `INTENT.md`「後處理」，設定方法在 `docs/postprocess.md`。

## s2twp（轉字加台灣用詞）

用詞轉換會改掉台灣本來就在用的詞：

| 輸入 | s2twp 的結果 |
|---|---|
| 打開火狐、打開 Teams、打開 TG | 開啟火狐、開啟 Teams、開啟 TG |
| 這個項目的文件放在哪裡 | 這個專案的檔案放在哪裡 |
| 執行這個程序 | 執行這個程式 |
| 餐廳的菜單 | 餐廳的選單 |
| 支持他 | 支援他 |
| 內存不夠 | 記憶體不夠（這個是對的） |

輸入是簡體或繁體都一樣：用詞表是照詞對應，不分輸入是哪一種字。

## s2tw（只轉字）

- 設定檔 `s2tw.json`：先用 `STPhrases`（加上建置時產生的 `STPhrases_GeneratedFromRegionalPhrases`）斷詞，詞優先、再查 `STCharacters`；接著套 `TWVariantsPhrases`、`TWVariants`。每份字典取第一個候選。
- 測試集 22 句與探測用的詞，轉成簡體再用 s2tw 轉回來，只有「台」不同：`STCharacters` 的「台」第一個候選是「臺」，詞表也是（台湾→臺灣、台积电→臺積電）。
- **輸入已經是繁體時會改壞**：干擾→幹擾、鄰里長→鄰裡長、台灣→臺灣。原因是這些字在繁體裡也用，但在簡轉繁的字表裡會被轉成別的字。
