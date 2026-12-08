package wyoming

import (
	"bufio"
	"bytes"
	"strconv"
	"strings"
	"testing"
)

// 官方實作把 data 放在 header 之後、用 data_length 標長度，也可能在 header 裡直接帶 data；
// 兩者要合併，否則讀不到 transcript 的 text 或 info 的內容。
func TestReadMergesInlineAndTrailingData(t *testing.T) {
	data := `{"text":"打開 Teams"}`
	raw := `{"type":"transcript","data":{"language":"zh"},"data_length":` + strconv.Itoa(len(data)) + `,"version":"1.12.0"}` + "\n" + data
	e, err := Read(bufio.NewReader(strings.NewReader(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if e.Type != "transcript" || e.Text() != "打開 Teams" || e.Data["language"] != "zh" {
		t.Fatalf("got %+v", e)
	}
}

func TestWriteReadRoundTripKeepsPayload(t *testing.T) {
	var buf bytes.Buffer
	pcm := []byte{1, 2, 3, 4}
	if err := Write(&buf, AudioChunk(pcm, 100)); err != nil {
		t.Fatal(err)
	}
	if err := Write(&buf, AudioStop(200)); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(&buf)
	e, err := Read(r)
	if err != nil {
		t.Fatal(err)
	}
	if e.Type != "audio-chunk" || !bytes.Equal(e.Payload, pcm) || e.Data["rate"] != float64(16000) || e.Data["timestamp"] != float64(100) {
		t.Fatalf("got %+v", e)
	}
	// payload 讀錯長度的話，下一則訊息就會解析失敗。
	e, err = Read(r)
	if err != nil || e.Type != "audio-stop" {
		t.Fatalf("got %+v, %v", e, err)
	}
}

// 我們的 daemon 用 rtfs_vad 明確宣告；別人的 server 只有 requires_external_vad，
// 官方預設為 true，沒寫就不能當成會自己判斷講完，明確寫 false 則當成一定會。
func TestVADMode(t *testing.T) {
	cases := map[string]VADMode{
		`{"asr":[{"name":"a"}]}`:                                                    VADNever,
		`{"asr":[{"name":"a","requires_external_vad":true}]}`:                       VADNever,
		`{"asr":[{"name":"a","requires_external_vad":false}]}`:                      VADAlways,
		`{"asr":[{"name":"a","requires_external_vad":true,"rtfs_vad":"optional"}]}`: VADOptional,
		`{"asr":[{"name":"a","requires_external_vad":true,"rtfs_vad":"bogus"}]}`:    VADNever,
	}
	for data, want := range cases {
		raw := `{"type":"info","data_length":` + strconv.Itoa(len(data)) + "}\n" + data
		e, err := Read(bufio.NewReader(strings.NewReader(raw)))
		if err != nil {
			t.Fatal(err)
		}
		var info Info
		if err := e.Decode(&info); err != nil {
			t.Fatal(err)
		}
		if got := info.ASR[0].VAD(); got != want {
			t.Errorf("%s: got %v, want %v", data, got, want)
		}
	}
}

// SetVAD 要讓別人的 client 也看得懂：只有 always 才宣告不需要外部 VAD。
func TestSetVADKeepsWyomingFieldConsistent(t *testing.T) {
	for _, m := range []VADMode{VADNever, VADOptional, VADAlways} {
		var p ASRProgram
		p.SetVAD(m)
		if p.VAD() != m || *p.RequiresExternalVAD != (m != VADAlways) {
			t.Errorf("%s: got %+v", m, p)
		}
	}
}

// intent 放在標準欄位 context 裡，別人的 server 才會忽略而不是報錯；
// 沒給就不送，daemon 用預設。
func TestTranscribeIntentInContext(t *testing.T) {
	e := Transcribe("zh-TW", "launcher")
	c, ok := e.Data["context"].(map[string]any)
	if !ok || c["intent"] != "launcher" || e.Data["language"] != "zh-TW" {
		t.Errorf("got %v", e.Data)
	}
	if e := Transcribe("", ""); len(e.Data) != 0 {
		t.Errorf("沒給參數時不該送任何欄位：got %v", e.Data)
	}
}
