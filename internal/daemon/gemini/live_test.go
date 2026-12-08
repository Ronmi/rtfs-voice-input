package gemini

import (
	"testing"

	"google.golang.org/genai"

	"git.ronmi.tw/ronmi/rtfs-voice-input/internal/daemon"
	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

func content(sc genai.LiveServerContent) *genai.LiveServerMessage {
	return &genai.LiveServerMessage{ServerContent: &sc}
}

func types(events []wyoming.Event) []string {
	var out []string
	for _, e := range events {
		out = append(out, e.Type)
	}
	return out
}

// 逐字模式：每段講完的結果要接起來，部分結果是「已確定的＋目前這段的暫定結果」；
// 中途停頓的 generation_complete 不能當成整句結束，否則後半句會被丟掉。
func TestLiveTranscriptVerbatim(t *testing.T) {
	var tr liveTranscript
	steps := []struct {
		msg     *genai.LiveServerMessage
		ended   bool
		partial string // 預期最後一個 transcript-chunk；空字串代表不該有
		done    bool
	}{
		{&genai.LiveServerMessage{VoiceActivity: &genai.VoiceActivity{}}, false, "", false},
		{content(genai.LiveServerContent{InterimInputTranscription: &genai.Transcription{Text: "打開"}}), false, "打開", false},
		{content(genai.LiveServerContent{InputTranscription: &genai.Transcription{Text: "打開 TG，"}}), false, "打開 TG，", false},
		{content(genai.LiveServerContent{GenerationComplete: true}), false, "", false},
		{content(genai.LiveServerContent{InterimInputTranscription: &genai.Transcription{Text: "然後"}}), false, "打開 TG，然後", false},
		{content(genai.LiveServerContent{InputTranscription: &genai.Transcription{Text: "然後關掉。"}}), true, "打開 TG，然後關掉。", false},
		{content(genai.LiveServerContent{GenerationComplete: true}), true, "", true},
	}
	var all []wyoming.Event
	for i, s := range steps {
		events, done := tr.handle(s.msg, s.ended)
		all = append(all, events...)
		var partial string
		for _, e := range events {
			if e.Type == "transcript-chunk" {
				partial = e.Text()
			}
		}
		if partial != s.partial || done != s.done {
			t.Fatalf("第 %d 步：partial=%q done=%v，事件 %v", i, partial, done, types(events))
		}
	}
	got := types(all)
	if got[0] != "transcript-start" || got[len(got)-2] != "transcript-stop" || got[len(got)-1] != "transcript" {
		t.Fatalf("事件順序不符合 Wyoming 的串流格式：%v", got)
	}
	if final := all[len(all)-1].Text(); final != "打開 TG，然後關掉。" {
		t.Fatalf("最終結果：%q", final)
	}
}

// SMART 模式的 input_transcription 是到目前為止的完整結果，要取代而不是接起來。
func TestLiveTranscriptSmartReplaces(t *testing.T) {
	tr := liveTranscript{smart: true}
	tr.handle(content(genai.LiveServerContent{InputTranscription: &genai.Transcription{Text: "測試一下"}}), true)
	tr.handle(content(genai.LiveServerContent{InputTranscription: &genai.Transcription{Text: "測試一下，好。"}}), true)
	events, done := tr.handle(content(genai.LiveServerContent{GenerationComplete: true}), true)
	if !done || events[len(events)-1].Text() != "測試一下，好。" {
		t.Fatalf("got %v %v", done, events)
	}
}

// Gemini 要 cmn-Hant-TW 才會輸出繁體：CLI 傳的 BCP-47 依對應表換成 Gemini 的代碼，
// 表裡沒有的照 CLI 的（換後端時 rtfs 不用改）；CLI 沒指定時用設定的語系。
// 對應表來自設定檔時 key 已被 viper 轉成小寫，也要對得上。
func TestLiveLanguage(t *testing.T) {
	l := &Live{Language: "zh-TW", Codes: map[string]string{"zh-tw": "cmn-Hant-TW", "zh-hans": "cmn-Hans-CN"}}
	for in, want := range map[string]string{
		"": "cmn-Hant-TW", "zh-TW": "cmn-Hant-TW", "zh-Hans-SG": "cmn-Hans-CN", "zh-CN": "zh-CN", "en-US": "en-US",
	} {
		if got := l.language(daemon.Request{Language: in}); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}
