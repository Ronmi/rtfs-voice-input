package main

import (
	"bufio"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// fakeDaemon 是測試用的 daemon：收到的事件依序放進 got。
type fakeDaemon struct {
	conn net.Conn
	got  chan wyoming.Event
}

func newFakeDaemon(t *testing.T) (*fakeDaemon, net.Conn, *bufio.Reader) {
	client, server := net.Pipe()
	d := &fakeDaemon{conn: server, got: make(chan wyoming.Event, 100)}
	go func() {
		r := bufio.NewReader(server)
		for {
			e, err := wyoming.Read(r)
			if err != nil {
				close(d.got)
				return
			}
			d.got <- e
		}
	}()
	t.Cleanup(func() {
		_ = client.Close()
		_ = server.Close()
	})
	return d, client, bufio.NewReader(client)
}

func (d *fakeDaemon) send(t *testing.T, e wyoming.Event) {
	t.Helper()
	if err := wyoming.Write(d.conn, e); err != nil {
		t.Fatal(err)
	}
}

// waitFor 等到收到指定類型的事件，回傳途中收到的所有事件類型。
func (d *fakeDaemon) waitFor(t *testing.T, typ string) []string {
	t.Helper()
	var seen []string
	for {
		select {
		case e, ok := <-d.got:
			if !ok {
				t.Fatalf("連線關閉，沒等到 %s；途中收到 %v", typ, seen)
			}
			seen = append(seen, e.Type)
			if e.Type == typ {
				return seen
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("逾時，沒等到 %s；途中收到 %v", typ, seen)
		}
	}
}

// fakeMic 模擬錄音：Stop 之前一直有資料，Stop 後回傳 io.EOF。
type fakeMic struct {
	r *io.PipeReader
	w *io.PipeWriter
}

func newFakeMic() *fakeMic {
	r, w := io.Pipe()
	m := &fakeMic{r, w}
	go func() {
		for {
			if _, err := w.Write(make([]byte, wyoming.ChunkBytes)); err != nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	return m
}

func (m *fakeMic) stop() { _ = m.w.Close() }

type result struct {
	events []map[string]any
	err    error
}

func start(t *testing.T, conn net.Conn, r *bufio.Reader, audio io.Reader, stop func(), cmds <-chan string) <-chan result {
	done := make(chan result, 1)
	go func() {
		var res result
		res.err = run(t.Context(), conn, r, wyoming.Transcribe("zh", ""), audio, stop, cmds, func(m map[string]any) error {
			res.events = append(res.events, m)
			return nil
		})
		done <- res
	}()
	return done
}

func wait(t *testing.T, ch <-chan result) result {
	t.Helper()
	select {
	case res := <-ch:
		return res
	case <-time.After(2 * time.Second):
		t.Fatal("run 沒有結束")
		return result{}
	}
}

// 按住說話：stop 後要送出 audio-stop，daemon 的結果變成 done 事件。
func TestStopProducesDone(t *testing.T) {
	d, conn, r := newFakeDaemon(t)
	mic := newFakeMic()
	cmds := make(chan string)
	ch := start(t, conn, r, mic.r, mic.stop, cmds)

	seen := d.waitFor(t, "audio-chunk")
	if seen[0] != "transcribe" || seen[1] != "audio-start" {
		t.Fatalf("開頭順序錯誤：%v", seen)
	}
	cmds <- "stop"
	d.waitFor(t, "audio-stop")
	d.send(t, wyoming.Event{Type: "transcript", Data: map[string]any{"text": "打開 Teams"}})

	res := wait(t, ch)
	if res.err != nil {
		t.Fatal(res.err)
	}
	last := res.events[len(res.events)-1]
	if res.events[0]["event"] != "transcribing" || last["event"] != "done" || last["text"] != "打開 Teams" || last["id"] == "" {
		t.Fatalf("事件不對：%v", res.events)
	}
}

// cancel 要直接結束，不能把錄音送去辨識。
func TestCancelDoesNotTranscribe(t *testing.T) {
	d, conn, r := newFakeDaemon(t)
	mic := newFakeMic()
	cmds := make(chan string)
	ch := start(t, conn, r, mic.r, mic.stop, cmds)

	d.waitFor(t, "audio-chunk")
	cmds <- "cancel"
	res := wait(t, ch)
	if !errors.Is(res.err, errCanceled) || len(res.events) != 0 {
		t.Fatalf("got %v, %v", res.err, res.events)
	}
}

// shell 當掉時 stdin 會 EOF，錄音中要視同 cancel，麥克風不能一直開著。
func TestStdinEOFWhileRecordingCancels(t *testing.T) {
	d, conn, r := newFakeDaemon(t)
	mic := newFakeMic()
	cmds := make(chan string)
	ch := start(t, conn, r, mic.r, mic.stop, cmds)

	d.waitFor(t, "audio-chunk")
	close(cmds)
	if res := wait(t, ch); !errors.Is(res.err, errCanceled) {
		t.Fatalf("got %v", res.err)
	}
}

// VAD 模式：daemon 說講完了，就要停止錄音並等結果，不需要 stdin 的 stop。
func TestVoiceStoppedEndsRecording(t *testing.T) {
	d, conn, r := newFakeDaemon(t)
	mic := newFakeMic()
	cmds := make(chan string)
	ch := start(t, conn, r, mic.r, mic.stop, cmds)

	d.waitFor(t, "audio-chunk")
	d.send(t, wyoming.Event{Type: "voice-stopped"})
	d.waitFor(t, "audio-stop")
	d.send(t, wyoming.Event{Type: "transcript", Data: map[string]any{"text": "我要練鼓了"}})

	res := wait(t, ch)
	if res.err != nil || res.events[len(res.events)-1]["text"] != "我要練鼓了" {
		t.Fatalf("got %v, %v", res.err, res.events)
	}
}

// 串流的部分結果要轉成 partial 事件。
func TestTranscriptChunkBecomesPartial(t *testing.T) {
	d, conn, r := newFakeDaemon(t)
	mic := newFakeMic()
	cmds := make(chan string)
	ch := start(t, conn, r, mic.r, mic.stop, cmds)

	d.waitFor(t, "audio-chunk")
	d.send(t, wyoming.Event{Type: "transcript-chunk", Data: map[string]any{"text": "打開"}})
	cmds <- "stop"
	d.waitFor(t, "audio-stop")
	d.send(t, wyoming.Event{Type: "transcript", Data: map[string]any{"text": "打開 Teams"}})

	res := wait(t, ch)
	if res.err != nil {
		t.Fatal(res.err)
	}
	// partial 與 transcribing 的先後不保證，只要求 partial 出現在 done 之前。
	for _, e := range res.events {
		if e["event"] == "done" {
			break
		}
		if e["event"] == "partial" && e["text"] == "打開" {
			return
		}
	}
	t.Fatalf("沒有在 done 之前收到 partial：%v", res.events)
}

// daemon 回報錯誤時要失敗（exit ≠ 0），訊息帶 daemon 的 text 讓 rtfs 顯示。
func TestDaemonErrorFails(t *testing.T) {
	d, conn, r := newFakeDaemon(t)
	mic := newFakeMic()
	ch := start(t, conn, r, mic.r, mic.stop, make(chan string))

	d.waitFor(t, "audio-chunk")
	d.send(t, wyoming.Event{Type: "error", Data: map[string]any{"text": "model not loaded"}})
	res := wait(t, ch)
	if res.err == nil || errors.Is(res.err, errCanceled) {
		t.Fatalf("got %v", res.err)
	}
}

// 錄音程式自己掛掉不能當成正常講完，否則會送出半截的辨識結果。
func TestRecorderFailureFails(t *testing.T) {
	d, conn, r := newFakeDaemon(t)
	pr, pw := io.Pipe()
	ch := start(t, conn, r, pr, func() {}, make(chan string))
	pw.CloseWithError(errors.New("pw-record died"))

	res := wait(t, ch)
	if res.err == nil || errors.Is(res.err, errCanceled) {
		t.Fatalf("got %v", res.err)
	}
	for _, typ := range drain(d) {
		if typ == "audio-stop" {
			t.Fatal("錄音失敗卻送出了 audio-stop")
		}
	}
}

func drain(d *fakeDaemon) []string {
	var seen []string
	for {
		select {
		case e := <-d.got:
			seen = append(seen, e.Type)
		case <-time.After(50 * time.Millisecond):
			return seen
		}
	}
}

// 我們自己的 daemon 跟 CLI 是同一個執行檔，版本不同代表升級後沒重啟，要擋下來；
// 其他人的 Wyoming server（例如 wyoming-faster-whisper）不比對版本。
func TestHandshakeChecksOwnDaemonVersion(t *testing.T) {
	cases := []struct {
		name, version string
		ok            bool
	}{
		{"rtfs-voice-input-ha", version, true},
		{"rtfs-voice-input-ha", "0.0.0-old", false},
		{"faster-whisper", "3.10.0", true},
	}
	for _, tc := range cases {
		client, server := net.Pipe()
		go func() {
			r := bufio.NewReader(server)
			if _, err := wyoming.Read(r); err != nil {
				return
			}
			e, _ := wyoming.Info{ASR: []wyoming.ASRProgram{{Name: tc.name, Version: tc.version, Installed: true}}}.Event()
			_ = wyoming.Write(server, e)
		}()
		_, err := handshake(client, bufio.NewReader(client))
		if (err == nil) != tc.ok {
			t.Errorf("%s %s: got %v", tc.name, tc.version, err)
		}
		_ = client.Close()
		_ = server.Close()
	}
}
