package ha

import (
	"bufio"
	"bytes"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// cli 模擬 CLI 那端的連線。
type cli struct {
	t    *testing.T
	conn net.Conn
	r    *bufio.Reader
}

func newDaemon(t *testing.T, ha http.HandlerFunc, vad bool) *cli {
	t.Helper()
	srv := httptest.NewServer(ha)
	t.Cleanup(srv.Close)
	c := &Config{
		URL: srv.URL + "/", Token: "secret", Entity: "stt.test", Language: "zh-TW",
		VAD: vad, Version: "1.2.3", Client: srv.Client(),
		Log: slog.New(slog.DiscardHandler),
	}
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	client, server := net.Pipe()
	go c.Handle(t.Context(), server)
	t.Cleanup(func() { _ = client.Close() })
	return &cli{t, client, bufio.NewReader(client)}
}

func (c *cli) send(e wyoming.Event) {
	c.t.Helper()
	if err := c.conn.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		c.t.Fatal(err)
	}
	if err := wyoming.Write(c.conn, e); err != nil {
		c.t.Fatalf("送出 %s 失敗：%v", e.Type, err)
	}
}

func (c *cli) recv() wyoming.Event {
	c.t.Helper()
	if err := c.conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		c.t.Fatal(err)
	}
	e, err := wyoming.Read(c.r)
	if err != nil {
		c.t.Fatalf("讀取 daemon 回應失敗：%v", err)
	}
	return e
}

func pcm(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i)
	}
	return b
}

// 音訊要原封不動、帶著正確的格式與 token 送到 HA，結果變成 transcript。
func TestStreamsAudioToHA(t *testing.T) {
	audio := pcm(3 * wyoming.ChunkBytes)
	var gotBody []byte
	var gotHeader, gotAuth, gotPath string
	c := newDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth, gotHeader = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("X-Speech-Content")
		gotBody, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"text":"打開 Teams","result":"success"}`)
	}, false)

	c.send(wyoming.Transcribe("zh-HK", ""))
	c.send(wyoming.AudioStart())
	for i := 0; i < len(audio); i += wyoming.ChunkBytes {
		c.send(wyoming.AudioChunk(audio[i:i+wyoming.ChunkBytes], 0))
	}
	c.send(wyoming.AudioStop(300))

	e := c.recv()
	if e.Type != "transcript" || e.Text() != "打開 Teams" {
		t.Fatalf("got %s %v", e.Type, e.Data)
	}
	if gotPath != "/api/stt/stt.test" || gotAuth != "Bearer secret" {
		t.Errorf("path=%q auth=%q", gotPath, gotAuth)
	}
	if gotHeader != "format=wav; codec=pcm; sample_rate=16000; bit_rate=16; channel=1; language=zh-HK" {
		t.Errorf("X-Speech-Content=%q", gotHeader)
	}
	if !bytes.Equal(gotBody, audio) {
		t.Errorf("HA 收到 %d bytes，應為 %d", len(gotBody), len(audio))
	}
}

// CLI 沒指定語言時用設定的語言（HA Cloud 的舊引擎需要帶地區的代碼）。
func TestDefaultLanguage(t *testing.T) {
	var gotHeader string
	c := newDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("X-Speech-Content")
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, `{"text":"","result":"success"}`)
	}, false)
	c.send(wyoming.Transcribe("", ""))
	c.send(wyoming.AudioStart())
	c.send(wyoming.AudioStop(0))
	c.recv()
	if !strings.HasSuffix(gotHeader, "language=zh-TW") {
		t.Errorf("X-Speech-Content=%q", gotHeader)
	}
}

// HA 的引擎自己判斷講完時會在音訊還沒送完就回結果；daemon 要馬上轉給 CLI
// （CLI 收到就停止錄音），之後的音訊不能卡住連線。
func TestEarlyResultIsForwardedBeforeAudioStop(t *testing.T) {
	c := newDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		// 跟 HA（aiohttp）一樣，不等請求內容讀完就送出回應。Go 的 HTTP/1 server
		// 預設會先把剩下的請求內容讀掉才回應，所以要開 full duplex 並 flush。
		_ = http.NewResponseController(w).EnableFullDuplex()
		buf := make([]byte, wyoming.ChunkBytes)
		_, _ = io.ReadFull(r.Body, buf)
		_, _ = io.WriteString(w, `{"text":"我要練鼓了","result":"success"}`)
		_ = http.NewResponseController(w).Flush()
	}, true)

	c.send(wyoming.Transcribe("", ""))
	c.send(wyoming.AudioStart())
	c.send(wyoming.AudioChunk(pcm(wyoming.ChunkBytes), 0))
	e := c.recv()
	if e.Type != "transcript" || e.Text() != "我要練鼓了" {
		t.Fatalf("got %s %v", e.Type, e.Data)
	}
	// CLI 收到結果之前可能已經多送了幾段，不能因此卡住。
	for range 20 {
		c.send(wyoming.AudioChunk(pcm(wyoming.ChunkBytes), 0))
	}
	c.send(wyoming.AudioStop(0))
}

// HA 的錯誤要變成 error 事件，CLI 才會失敗並用 OSD 顯示原因。
func TestHAErrorsBecomeErrorEvents(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"401": func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
		},
		"result error": func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = io.WriteString(w, `{"text":null,"result":"error"}`)
		},
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			c := newDaemon(t, h, false)
			c.send(wyoming.Transcribe("", ""))
			c.send(wyoming.AudioStart())
			c.send(wyoming.AudioChunk(pcm(wyoming.ChunkBytes), 0))
			c.send(wyoming.AudioStop(100))
			if e := c.recv(); e.Type != "error" || e.Text() == "" {
				t.Fatalf("got %s %v", e.Type, e.Data)
			}
		})
	}
}

// info 要讓 CLI 認得出版本，並照設定宣告是否自己判斷講完。
func TestInfo(t *testing.T) {
	for _, vad := range []bool{false, true} {
		c := newDaemon(t, func(http.ResponseWriter, *http.Request) {}, vad)
		c.send(wyoming.Event{Type: "describe"})
		e := c.recv()
		var info wyoming.Info
		if err := e.Decode(&info); err != nil || e.Type != "info" || len(info.ASR) != 1 {
			t.Fatalf("got %s %v (%v)", e.Type, e.Data, err)
		}
		p := info.ASR[0]
		if p.Name != Name || p.Version != "1.2.3" || !p.Installed || (p.VAD() == wyoming.VADAlways) != vad {
			t.Errorf("vad=%v: got %+v", vad, p)
		}
	}
}
