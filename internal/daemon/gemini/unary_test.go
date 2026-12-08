package gemini

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.ronmi.tw/ronmi/rtfs-voice-input/internal/daemon"
	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// generateRequest 是 generateContent 請求裡我們關心的部分。
type generateRequest struct {
	Contents []struct {
		Parts []struct {
			InlineData struct {
				MIMEType string `json:"mimeType"`
				Data     string `json:"data"`
			} `json:"inlineData"`
		} `json:"parts"`
	} `json:"contents"`
	SystemInstruction struct {
		Parts []struct {
			Text string `json:"text"`
		} `json:"parts"`
	} `json:"systemInstruction"`
}

type unaryCLI struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
}

func newUnary(t *testing.T, handler http.HandlerFunc) *unaryCLI {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	client, err := NewClient(t.Context(), "test-key", srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	u := &Unary{Client: client, Model: "test-model", Language: "zh-TW", Prompts: map[string]string{"zh-TW": "PROMPT"}, Log: slog.New(slog.DiscardHandler)}
	c, s := net.Pipe()
	go daemon.Handle(t.Context(), s, u, u.Log)
	t.Cleanup(func() { _ = c.Close() })
	return &unaryCLI{t, c, bufio.NewReader(c)}
}

func (c *unaryCLI) send(e wyoming.Event) {
	c.t.Helper()
	_ = c.conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if err := wyoming.Write(c.conn, e); err != nil {
		c.t.Fatal(err)
	}
}

func (c *unaryCLI) recv() wyoming.Event {
	c.t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	e, err := wyoming.Read(c.r)
	if err != nil {
		c.t.Fatal(err)
	}
	return e
}

func (c *unaryCLI) transcribe(tr wyoming.Event, pcm []byte) wyoming.Event {
	c.send(tr)
	c.send(wyoming.AudioStart())
	c.send(wyoming.AudioChunk(pcm, 0))
	c.send(wyoming.AudioStop(0))
	return c.recv()
}

// 錄到的音訊要包成 wav 原樣送出，連同 prompt；請求帶的熱詞附在 prompt 後面。
func TestUnarySendsAudioAndPrompt(t *testing.T) {
	var got generateRequest
	var path, key string
	c := newUnary(t, func(w http.ResponseWriter, r *http.Request) {
		path, key = r.URL.Path, r.Header.Get("X-Goog-Api-Key")
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		_, _ = io.WriteString(w, `{"candidates":[{"content":{"role":"model","parts":[{"text":"打開火狐\n"}]}}]}`)
	})
	pcm := []byte{1, 2, 3, 4, 5, 6}
	tr := wyoming.Transcribe("", "")
	tr.Data["transcript_names"] = []string{"Nora"}
	tr.Data["transcript_terms"] = []string{"MuseScore", "Nora"}
	e := c.transcribe(tr, pcm)

	if e.Type != "transcript" || e.Text() != "打開火狐" {
		t.Fatalf("got %s %v", e.Type, e.Data)
	}
	if path != "/v1beta/models/test-model:generateContent" || key != "test-key" {
		t.Errorf("path=%q key=%q", path, key)
	}
	part := got.Contents[0].Parts[0].InlineData
	data, _ := base64.StdEncoding.DecodeString(part.Data)
	if part.MIMEType != "audio/wav" || !bytes.Equal(data[44:], pcm) || string(data[:4]) != "RIFF" {
		t.Errorf("音訊：%s %d bytes", part.MIMEType, len(data))
	}
	prompt := got.SystemInstruction.Parts[0].Text
	if !strings.HasPrefix(prompt, "PROMPT") || !strings.Contains(prompt, "Nora、MuseScore。") {
		t.Errorf("prompt=%q", prompt)
	}
}

// 額度用完時要清楚告訴使用者原因（CLI 會顯示在 OSD），不能只說失敗。
func TestUnaryQuotaError(t *testing.T) {
	c := newUnary(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"code":429,"message":"quota exceeded","status":"RESOURCE_EXHAUSTED"}}`)
	})
	e := c.transcribe(wyoming.Transcribe("", ""), []byte{0, 0})
	if e.Type != "error" || !strings.Contains(e.Text(), "429") || !strings.Contains(e.Text(), "上限") {
		t.Fatalf("got %s %q", e.Type, e.Text())
	}
}

// prompt 依語系挑：使用者設定的優先，其次內建的台灣華語，都沒有就用通用的並帶入語系
// （避免模型把其他語言翻成中文或英文）；熱詞的說明跟著 prompt 的語言。
func TestUnaryPromptByLanguage(t *testing.T) {
	u := &Unary{Language: "zh-TW", Prompts: map[string]string{"ja": "JA"}}
	cases := []struct {
		language, prefix, contains string
	}{
		{"", DefaultPrompt[:30], "不要硬套：Nora。"},
		{"zh-Hant-HK", DefaultPrompt[:30], "不要硬套：Nora。"},
		{"ja-JP", "JA", "forcing a match: Nora."},
		{"en-US", "You are", "speaks en-US"},
		{"zh-CN", "You are", "speaks zh-CN"},
	}
	for _, c := range cases {
		got := u.prompt(daemon.Request{Language: c.language, Names: []string{"Nora"}})
		if !strings.HasPrefix(got, c.prefix) || !strings.Contains(got, c.contains) {
			t.Errorf("%q → %q", c.language, got)
		}
	}
}
