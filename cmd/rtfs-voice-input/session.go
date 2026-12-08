package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

const (
	// 連線與握手的逾時以遠端 daemon 為準（例如人在外面，連 homelab 有顯卡的
	// 主機上跑的模型），不是只考慮本機的約 9 ms。
	dialTimeout     = 3 * time.Second
	describeTimeout = 5 * time.Second
	// 音訊送完之後等最終結果的上限。
	transcriptTimeout = 60 * time.Second
)

// errCanceled 表示使用者取消（cancel 或 stdin EOF），不算失敗。
var errCanceled = errors.New("canceled")

// connect 連上 daemon 並用 describe／info 握手，回傳要用的語音辨識程式。
func connect(ctx context.Context, uri string) (net.Conn, *bufio.Reader, wyoming.ASRProgram, error) {
	host, err := wyoming.ParseURI(uri)
	if err != nil {
		return nil, nil, wyoming.ASRProgram{}, err
	}
	d := net.Dialer{Timeout: dialTimeout}
	conn, err := d.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, nil, wyoming.ASRProgram{}, fmt.Errorf("連不到語音辨識服務 %s，可能還沒啟用任何 daemon：%w", uri, err)
	}
	r := bufio.NewReader(conn)
	p, err := handshake(conn, r)
	if err != nil {
		_ = conn.Close() // 握手失敗才是要回報的錯誤
		return nil, nil, wyoming.ASRProgram{}, err
	}
	return conn, r, p, nil
}

// handshake 送 describe、等 info，回傳第一個已安裝的語音辨識程式（transcribe
// 不指定程式，server 用的就是它）。
func handshake(conn net.Conn, r *bufio.Reader) (wyoming.ASRProgram, error) {
	var none wyoming.ASRProgram
	if err := conn.SetDeadline(time.Now().Add(describeTimeout)); err != nil {
		return none, err
	}
	if err := wyoming.Write(conn, wyoming.Event{Type: "describe"}); err != nil {
		return none, fmt.Errorf("送出 describe 失敗：%w", err)
	}
	var e wyoming.Event
	for {
		var err error
		if e, err = wyoming.Read(r); err != nil {
			return none, fmt.Errorf("等待 daemon 回應 info 失敗：%w", err)
		}
		if e.Type == "info" {
			break
		}
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return none, err
	}
	var info wyoming.Info
	if err := e.Decode(&info); err != nil {
		return none, fmt.Errorf("無法解析 daemon 的 info：%w", err)
	}
	var asr []wyoming.ASRProgram
	for _, p := range info.ASR {
		if p.Installed {
			asr = append(asr, p)
		}
	}
	if len(asr) == 0 {
		return none, errors.New("這個 daemon 沒有提供語音辨識")
	}
	// 我們自己的 daemon 跟 CLI 是同一個執行檔，版本不同代表升級後 daemon 還沒重啟。
	for _, p := range asr {
		if strings.HasPrefix(p.Name, appName) && p.Version != version {
			return none, fmt.Errorf("daemon %s 的版本（%s）跟 CLI（%s）不同，請重啟服務", p.Name, p.Version, version)
		}
	}
	return asr[0], nil
}

// checkVAD 確認 listen --vad 可用。optional 還沒有要求 daemon 開 VAD 的方式，
// 所以目前只接受 always。
func checkVAD(p wyoming.ASRProgram) error {
	if p.VAD() != wyoming.VADAlways {
		return errors.New("這個 daemon 不支援 VAD（不會自己判斷講完）")
	}
	return nil
}

// run 送出 transcribe 事件，把 audio 串流給 daemon，再等最終結果，過程中用 emit
// 輸出 listen 的事件。
//
// audio 回傳 io.EOF 代表音訊正常結束；其他錯誤代表錄音失敗。stopAudio 要讓
// audio 盡快結束。cmds 是 stdin 讀到的指令，關閉代表 EOF；不收指令時傳 nil。
// ctx 結束（例如收到 SIGTERM）視同 cancel。
func run(ctx context.Context, conn io.Writer, r *bufio.Reader, transcribe wyoming.Event, audio io.Reader, stopAudio func(), cmds <-chan string, emit func(map[string]any) error) error {
	if err := wyoming.Write(conn, transcribe); err != nil {
		return err
	}
	if err := wyoming.Write(conn, wyoming.AudioStart()); err != nil {
		return err
	}

	type daemonMsg struct {
		e   wyoming.Event
		err error
	}
	events := make(chan daemonMsg)
	go func() {
		for {
			e, err := wyoming.Read(r)
			events <- daemonMsg{e, err}
			if err != nil {
				return
			}
		}
	}()

	type audioMsg struct {
		pcm []byte
		err error
	}
	chunks := make(chan audioMsg)
	go func() {
		for {
			buf := make([]byte, wyoming.ChunkBytes)
			n, err := io.ReadFull(audio, buf)
			if n > 0 {
				chunks <- audioMsg{pcm: buf[:n]}
			}
			if err != nil {
				if errors.Is(err, io.ErrUnexpectedEOF) {
					err = io.EOF
				}
				chunks <- audioMsg{err: err}
				return
			}
		}
	}()

	var (
		sent      int64 // 已送出的音訊位元組數
		stopping  bool  // 已要求停止錄音（stop 或 voice-stopped）
		timeout   <-chan time.Time
		audioDone bool
	)
	ms := func() int64 { return sent * 1000 / (wyoming.Rate * wyoming.Width * wyoming.Channels) }
	stop := func() {
		if !stopping {
			stopping = true
			stopAudio()
		}
	}

	for {
		select {
		case m := <-chunks:
			if m.err != nil {
				if !errors.Is(m.err, io.EOF) {
					return m.err
				}
				chunks = nil
				audioDone = true
				stopping = true
				if err := wyoming.Write(conn, wyoming.AudioStop(ms())); err != nil {
					return err
				}
				if err := emit(map[string]any{"event": "transcribing"}); err != nil {
					return err
				}
				timeout = time.After(transcriptTimeout)
				continue
			}
			if err := wyoming.Write(conn, wyoming.AudioChunk(m.pcm, ms())); err != nil {
				return err
			}
			sent += int64(len(m.pcm))

		case cmd, ok := <-cmds:
			switch {
			case !ok:
				// EOF：錄音中視同 cancel，麥克風不會被沒人管的程式開著。
				// 已經停止錄音後就只是等結果，不必中斷。
				cmds = nil
				if !stopping {
					return errCanceled
				}
			case cmd == "stop":
				stop()
			case cmd == "cancel":
				return errCanceled
			default:
				warnf("忽略不認得的指令：%q", cmd)
			}

		case m := <-events:
			if m.err != nil {
				return fmt.Errorf("與 daemon 的連線中斷：%w", m.err)
			}
			switch m.e.Type {
			case "voice-stopped":
				stop()
			case "transcript-chunk":
				if err := emit(map[string]any{"event": "partial", "text": m.e.Text()}); err != nil {
					return err
				}
			case "transcript":
				if !audioDone {
					// daemon 自己判斷講完就給結果時，把剩下的錄音停掉。
					stop()
				}
				return emit(map[string]any{"event": "done", "id": newID(), "text": m.e.Text()})
			case "error":
				return fmt.Errorf("daemon 回報錯誤：%s", m.e.Text())
			}

		case <-ctx.Done():
			return errCanceled

		case <-timeout:
			return fmt.Errorf("等待辨識結果逾時（%s）", transcriptTimeout)
		}
	}
}

// newID 產生像 20261126-153012-ab12 的紀錄編號。
func newID() string {
	b := make([]byte, 2)
	rand.Read(b)
	return time.Now().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}
