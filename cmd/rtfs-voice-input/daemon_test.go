package main

import (
	"testing"

	"git.ronmi.tw/ronmi/rtfs-voice-input/internal/lang"
)

// 語系對應表：沒設定時用內建的（台灣華語要換成 cmn-Hant-TW）；設定檔寫了就整張取代。
func TestGeminiLiveLanguagesConfig(t *testing.T) {
	for _, c := range []struct {
		yaml  string
		zhCN  string // zh-CN 換成什麼；空字串代表表裡沒有
		total int
	}{
		{"uri: tcp://127.0.0.1:10300\n", "cmn-Hans-CN", 4},
		{"gemini-live-languages:\n  ja-JP: ja-JP\n  zh-TW: cmn-Hant-TW\n", "", 2},
	} {
		useConfig(t, c.yaml)
		if err := config.BindPFlags(newDaemonGeminiLiveCmd().Flags()); err != nil {
			t.Fatal(err)
		}
		m := config.GetStringMapString("gemini-live-languages")
		tw, _ := lang.Lookup(m, "zh-TW")
		cn, _ := lang.Lookup(m, "zh-CN")
		if tw != "cmn-Hant-TW" || cn != c.zhCN || len(m) != c.total {
			t.Errorf("%q → %v", c.yaml, m)
		}
	}
}
