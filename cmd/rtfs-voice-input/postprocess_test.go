package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

// useConfig 讓這個測試用 yaml 這份設定檔。
func useConfig(t *testing.T, yaml string) {
	t.Helper()
	old := config
	config = viper.New()
	t.Cleanup(func() { config = old })
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	config.SetConfigFile(path)
	if err := config.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
}

func postprocessText(t *testing.T, in string) string {
	t.Helper()
	p, err := newPostprocess()
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := postprocessed(p, func(m map[string]any) error { got = m; return nil })(map[string]any{"event": "done", "text": in}); err != nil {
		t.Fatal(err)
	}
	return got["text"].(string)
}

// 沒寫 postprocess 時不做後處理：簡轉繁之類只對部分使用者有用的處理要自己設定。
func TestPostprocessDefaultIsNone(t *testing.T) {
	useConfig(t, "uri: tcp://127.0.0.1:10300\n")
	if got := postprocessText(t, "打开火狐"); got != "打开火狐" {
		t.Errorf("得到 %q", got)
	}
}

// 設定檔寫的步驟與替換表要照用；英文的大小寫不能被 viper 改掉。
func TestPostprocessFromConfigFile(t *testing.T) {
	useConfig(t, `postprocess:
  - type: command
    command: [sed, "s/区/區/g"]
  - type: replace
    pairs:
      - {from: T區, to: TG}
      - {from: 打開 TEAMS, to: 打開 Teams}
`)
	if got := postprocessText(t, "打開 T区"); got != "打開 TG" {
		t.Errorf("得到 %q", got)
	}
	if got := postprocessText(t, "打開 TEAMS"); got != "打開 Teams" {
		t.Errorf("得到 %q", got)
	}
}

// 後處理失敗時，done 仍然要帶著原文送出。
func TestPostprocessFailureStillEmits(t *testing.T) {
	useConfig(t, "postprocess:\n  - type: command\n    command: [sh, -c, \"exit 1\"]\n")
	if got := postprocessText(t, "打開火狐"); got != "打開火狐" {
		t.Errorf("得到 %q", got)
	}
}

func TestPostprocessBadConfigFails(t *testing.T) {
	useConfig(t, "postprocess:\n  - type: s2tw\n")
	if _, err := newPostprocess(); err == nil {
		t.Error("不認得的種類應該要失敗")
	}
}

// 設定檔的 languages 依這次的 --language（或設定檔的 language）挑步驟。
func TestPostprocessByLanguage(t *testing.T) {
	yaml := "postprocess:\n  - type: command\n    command: [sed, \"s/开/開/g\"]\n    languages: [zh-TW]\n"
	useConfig(t, yaml)
	if got := postprocessText(t, "打开"); got != "打开" {
		t.Errorf("沒有語系：得到 %q", got)
	}
	useConfig(t, yaml+"language: zh-TW\n")
	if got := postprocessText(t, "打开"); got != "打開" {
		t.Errorf("zh-TW：得到 %q", got)
	}
	// rtfs 不指定語系時（交給後端預設），用 "" 讓步驟照樣執行。
	useConfig(t, strings.Replace(yaml, "[zh-TW]", `[zh-TW, ""]`, 1))
	if got := postprocessText(t, "打开"); got != "打開" {
		t.Errorf(`[zh-TW, ""] 沒有語系：得到 %q`, got)
	}
	useConfig(t, strings.Replace(yaml, "[zh-TW]", `[zh-TW, ""]`, 1)+"language: ja\n")
	if got := postprocessText(t, "打开"); got != "打开" {
		t.Errorf(`[zh-TW, ""] ja：得到 %q`, got)
	}
}
