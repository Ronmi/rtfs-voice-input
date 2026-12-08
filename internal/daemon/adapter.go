package daemon

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"net"
	"sync"

	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// Request 是一次辨識的參數，來自 transcribe 事件。
type Request struct {
	Language string
	// Names 與 Terms 是 Wyoming 的熱詞（transcript_names 優先）。
	Names []string
	Terms []string
	// Intent 是 rtfs 給的情境（transcribe 的 context.intent），開放的字串；
	// 空字串代表沒給。怎麼用（對應 prompt、熱詞，或忽略）由各後端決定，
	// 不認得的 intent 要當成預設。
	Intent string
}

// Backend 是一種語音辨識後端。Handle 負責 Wyoming 那一側，後端只管辨識。
type Backend interface {
	// Info 回傳 info 事件裡的語音辨識程式。
	Info() wyoming.ASRProgram
	// Start 開始一次辨識，不能阻塞（連線之類的事在背景做）。
	// send 把結果（transcript、transcript-chunk、error……）送回 CLI，可以在任何 goroutine 呼叫。
	// ctx 在 CLI 斷線或 daemon 結束時取消，後端要跟著中止。
	Start(ctx context.Context, req Request, send func(wyoming.Event)) Session
}

// Session 是進行中的一次辨識。
type Session interface {
	// Write 收到一段音訊（audio-chunk）。後端已經結束（例如提早回了結果）時
	// 要直接丟掉，不能卡住。
	Write(pcm []byte)
	// End 表示音訊結束（audio-stop）。
	End()
}

// Handle 處理一條 CLI 的連線，直到 CLI 斷線或 ctx 結束。
func Handle(ctx context.Context, conn net.Conn, b Backend, log *slog.Logger) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // CLI 斷線（例如 cancel）就中止進行中的辨識
	defer func() { _ = conn.Close() }()
	go func() {
		<-ctx.Done()
		_ = conn.Close() // daemon 結束時讓 Read 返回
	}()

	var mu sync.Mutex
	send := func(e wyoming.Event) {
		mu.Lock()
		defer mu.Unlock()
		if err := wyoming.Write(conn, e); err != nil {
			log.Debug("寫回 CLI 失敗", "err", err)
		}
	}

	r := bufio.NewReader(conn)
	var (
		req  Request
		sess Session // nil 代表目前沒有進行中的辨識
	)
	for {
		e, err := wyoming.Read(r)
		if err != nil {
			return
		}
		switch e.Type {
		case "describe":
			info, err := wyoming.Info{ASR: []wyoming.ASRProgram{b.Info()}}.Event()
			if err != nil {
				send(wyoming.Error(err.Error()))
				continue
			}
			send(info)

		case "transcribe":
			req = Request{}
			if err := e.Decode(&struct {
				Language *string   `json:"language"`
				Names    *[]string `json:"transcript_names"`
				Terms    *[]string `json:"transcript_terms"`
			}{&req.Language, &req.Names, &req.Terms}); err != nil {
				send(wyoming.Error(fmt.Sprintf("無法解析 transcribe：%v", err)))
				return
			}
			// context 是 Wyoming 的開放欄位，別人的 client 可能放別的結構；
			// 解析不了就當成沒給 intent，不中斷這次辨識。
			if c, ok := e.Data["context"].(map[string]any); ok {
				req.Intent, _ = c["intent"].(string)
			}

		case "audio-start":
			var f wyoming.AudioFormat
			if err := e.Decode(&f); err != nil || !f.IsStandard() {
				send(wyoming.Error(fmt.Sprintf("不支援的音訊格式：%v", e.Data)))
				return
			}
			if sess != nil {
				sess.End()
			}
			// 這裡是 CLI 傳來的原值，空的代表交給後端的預設；實際用的語系由各後端記錄。
			log.Debug("開始辨識", "cli_language", req.Language, "intent", req.Intent)
			sess = b.Start(ctx, req, send)

		case "audio-chunk":
			if sess != nil {
				sess.Write(e.Payload)
			}

		case "audio-stop":
			if sess != nil {
				sess.End()
				sess = nil
			}
		}
	}
}
