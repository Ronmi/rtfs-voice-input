package postprocess

import (
	"strings"
	"testing"
	"time"
)

func build(t *testing.T, specs ...Spec) Pipeline {
	t.Helper()
	p, err := Build(specs, "")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func apply(t *testing.T, p Pipeline, in string) (string, error) {
	t.Helper()
	return p.Apply(in)
}

func cmdSpec(argv ...string) Spec {
	a := make([]any, len(argv))
	for i, s := range argv {
		a[i] = s
	}
	return Spec{Type: "command", Params: map[string]any{"command": a}}
}

func replaceSpec(from, to string) Spec {
	return Spec{Type: "replace", Params: map[string]any{"pairs": []any{
		map[string]any{"from": from, "to": to},
	}}}
}

// 外部指令的 stdout 就是結果（例如 opencc 簡轉繁）；行尾的換行不能跟著送給 rtfs。
func TestCommandUsesStdout(t *testing.T) {
	p := build(t, cmdSpec("sed", "s/开/開/g"))
	got, err := apply(t, p, "打开火狐")
	if err != nil {
		t.Fatal(err)
	}
	if got != "打開火狐" {
		t.Errorf("得到 %q", got)
	}
}

// 指令失敗、找不到、逾時時，說出來的話不能消失：沿用原文，後面的步驟照跑，並回報錯誤。
func TestCommandFailureKeepsText(t *testing.T) {
	slow := cmdSpec("sleep", "5")
	slow.Params["timeout"] = "100ms"
	for name, failing := range map[string]Spec{
		"exit≠0": cmdSpec("sh", "-c", "echo boom >&2; exit 3"),
		"找不到":    cmdSpec("rtfs-voice-input-no-such-command"),
		"逾時":     slow,
	} {
		start := time.Now()
		got, err := apply(t, build(t, failing, replaceSpec("火爐", "火狐")), "打開火爐")
		if got != "打開火狐" {
			t.Errorf("%s：得到 %q", name, got)
		}
		if err == nil {
			t.Errorf("%s：沒有回報錯誤", name)
		}
		if time.Since(start) > 2*time.Second {
			t.Errorf("%s：沒有照 timeout 結束", name)
		}
	}
}

// 錯誤訊息要帶指令自己的說明，使用者才知道怎麼修。
func TestCommandErrorIncludesStderr(t *testing.T) {
	_, err := apply(t, build(t, cmdSpec("sh", "-c", "echo boom >&2; exit 3")), "x")
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("錯誤是 %v", err)
	}
}

// 同一個位置有好幾條對得上時，寫在前面的優先，使用者才能控制結果。
func TestReplaceEarlierPairWins(t *testing.T) {
	p := build(t, Spec{Type: "replace", Params: map[string]any{"pairs": []any{
		map[string]any{"from": "火爐", "to": "火狐"},
		map[string]any{"from": "火", "to": "X"},
	}}})
	if got, _ := apply(t, p, "打開火爐點火"); got != "打開火狐點X" {
		t.Errorf("得到 %q", got)
	}
}

// 步驟照設定的順序執行：替換表寫繁體，就要排在簡轉繁後面才對得上簡體的輸出。
func TestPipelineRunsInOrder(t *testing.T) {
	conv := cmdSpec("sed", "s/开/開/g; s/炉/爐/g")
	rep := replaceSpec("火爐", "火狐")
	if got, _ := apply(t, build(t, conv, rep), "打开火炉"); got != "打開火狐" {
		t.Errorf("轉換在前：得到 %q", got)
	}
	if got, _ := apply(t, build(t, rep, conv), "打开火炉"); got != "打開火爐" {
		t.Errorf("replace 在前：得到 %q", got)
	}
}

// 設定打錯字要在開始錄音前報錯，不能默默變成「沒有後處理」。
func TestBuildRejectsBadConfig(t *testing.T) {
	badTimeout := cmdSpec("opencc")
	badTimeout.Params["timeout"] = "2"
	bad := [][]Spec{
		{{Type: "s2tw"}},
		{{Type: "command"}},
		{cmdSpec()},
		{badTimeout},
		{{Type: "command", Params: map[string]any{"cmd": []any{"opencc"}}}},
		{{Type: "replace", Params: map[string]any{"pair": []any{}}}},
		{{Type: "replace", Params: map[string]any{"pairs": []any{map[string]any{"to": "x"}}}}},
	}
	for _, specs := range bad {
		if _, err := Build(specs, ""); err == nil {
			t.Errorf("%+v 應該要失敗", specs)
		}
	}
}

// 簡轉繁之類只適用某些語系的步驟，換成其他語系時不能執行（s2tw 會改壞日文漢字）；
// 錯誤訊息的步驟編號要對得上設定檔，即使前面有步驟被略過。
func TestBuildFiltersByLanguage(t *testing.T) {
	zh := replaceSpec("开", "開")
	zh.Languages = []string{"zh-TW"}
	fail := cmdSpec("sh", "-c", "exit 1")
	specs := []Spec{zh, replaceSpec("火爐", "火狐"), fail}

	for language, want := range map[string]string{"zh-TW": "打開火狐", "ja": "打开火狐", "": "打开火狐"} {
		p, err := Build(specs, language)
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.Apply("打开火爐")
		if got != want {
			t.Errorf("%q：得到 %q，want %q", language, got, want)
		}
		if err == nil || !strings.Contains(err.Error(), "第 3 步") {
			t.Errorf("%q：錯誤 %v 應指向第 3 步", language, err)
		}
	}
}

// 這次用不到的步驟寫錯了，也要在開始錄音前報錯。
func TestBuildValidatesSkippedSteps(t *testing.T) {
	bad := Spec{Type: "command", Languages: []string{"ja"}}
	if _, err := Build([]Spec{bad}, "zh-TW"); err == nil {
		t.Error("應該要失敗")
	}
}
