package daemon

import (
	"bufio"
	"context"
	"log/slog"
	"net"
	"strconv"
	"testing"
	"time"

	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// fakeBackend 記下收到的請求與音訊，End 時回傳固定的結果。
type fakeBackend struct {
	reqs chan Request
}

func (f *fakeBackend) Info() wyoming.ASRProgram { return wyoming.ASRProgram{Name: "fake"} }

func (f *fakeBackend) Start(_ context.Context, req Request, send func(wyoming.Event)) Session {
	f.reqs <- req
	return &fakeSession{send: send}
}

type fakeSession struct {
	send func(wyoming.Event)
	n    int
}

func (s *fakeSession) Write(pcm []byte) { s.n += len(pcm) }
func (s *fakeSession) End()             { s.send(wyoming.Transcript(strconv.Itoa(s.n))) }

// 熱詞與 intent 要從 transcribe 事件傳到後端，日後 terms.txt 與依情境切換的
// prompt／熱詞才用得上；每次 transcribe 都要重新開始，不能沿用上一次的設定。
func TestHandlePassesRequestToBackend(t *testing.T) {
	b := &fakeBackend{reqs: make(chan Request, 3)}
	client, server := net.Pipe()
	go Handle(t.Context(), server, b, slog.New(slog.DiscardHandler))
	t.Cleanup(func() { _ = client.Close() })
	r := bufio.NewReader(client)

	send := func(e wyoming.Event) {
		t.Helper()
		_ = client.SetWriteDeadline(time.Now().Add(2 * time.Second))
		if err := wyoming.Write(client, e); err != nil {
			t.Fatal(err)
		}
	}
	recvText := func() string {
		t.Helper()
		_ = client.SetReadDeadline(time.Now().Add(2 * time.Second))
		e, err := wyoming.Read(r)
		if err != nil || e.Type != "transcript" {
			t.Fatalf("got %+v, %v", e, err)
		}
		return e.Text()
	}

	tr := wyoming.Transcribe("zh", "launcher")
	tr.Data["transcript_names"] = []string{"Nora"}
	tr.Data["transcript_terms"] = []string{"MuseScore", "火狐"}
	send(tr)
	send(wyoming.AudioStart())
	send(wyoming.AudioChunk([]byte{1, 2, 3}, 0))
	send(wyoming.AudioStop(0))
	if got := recvText(); got != "3" {
		t.Errorf("後端收到的音訊長度：%s", got)
	}
	req := <-b.reqs
	if req.Language != "zh" || req.Intent != "launcher" || len(req.Names) != 1 || req.Names[0] != "Nora" || len(req.Terms) != 2 || req.Terms[1] != "火狐" {
		t.Errorf("got %+v", req)
	}

	send(wyoming.Transcribe("", ""))
	send(wyoming.AudioStart())
	send(wyoming.AudioStop(0))
	recvText()
	if req := <-b.reqs; req.Language != "" || req.Intent != "" || req.Names != nil || req.Terms != nil {
		t.Errorf("第二次沿用了上一次的設定：%+v", req)
	}

	// context 是 Wyoming 的開放欄位，別人的 client 放了別的結構也要照常辨識。
	tr = wyoming.Transcribe("", "")
	tr.Data["context"] = map[string]any{"intent": 42}
	send(tr)
	send(wyoming.AudioStart())
	send(wyoming.AudioStop(0))
	recvText()
	if req := <-b.reqs; req.Intent != "" {
		t.Errorf("不是字串的 intent 要當成沒給：%+v", req)
	}
}
