package lang

import "testing"

// 設定表通常只寫常見的代碼；rtfs 傳來更長或大小寫不同的代碼也要找得到，
// 但不能反過來用較長的 key 去涵蓋較短的代碼（zh-TW 的設定不能套到 zh-CN）。
func TestLookup(t *testing.T) {
	m := map[string]string{"zh-tw": "TW", "zh-Hant": "Hant", "en": "EN"}
	for tag, want := range map[string]string{
		"zh-TW":      "TW",
		"ZH-tw":      "TW",
		"zh-Hant-HK": "Hant",
		"en-US":      "EN",
		"zh-CN":      "",
		"zh":         "",
		"":           "",
	} {
		got, ok := Lookup(m, tag)
		if got != want || ok != (want != "") {
			t.Errorf("%q → %q %v, want %q", tag, got, ok, want)
		}
	}
}

func TestMatch(t *testing.T) {
	if !Match([]string{"ja", "zh"}, "zh-TW") {
		t.Error("zh 應涵蓋 zh-TW")
	}
	if Match([]string{"zh-TW"}, "zh") || Match([]string{"zh-TW"}, "") || Match(nil, "zh-TW") {
		t.Error("不該對上")
	}
	// 空字串代表「沒有指定語系」（rtfs 選不指定、交給後端預設），不能變成涵蓋所有語系。
	if !Match([]string{"zh-TW", ""}, "") || Match([]string{""}, "ja") {
		t.Error("空字串只對上沒有語系")
	}
}
