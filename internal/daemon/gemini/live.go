package gemini

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/genai"

	"git.ronmi.tw/ronmi/rtfs-voice-input/internal/daemon"
	"git.ronmi.tw/ronmi/rtfs-voice-input/internal/lang"
	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// LiveName 是 Live 版在 info 裡的名稱。
const LiveName = "rtfs-voice-input-gemini-live"

const (
	// liveBuffer 是連線建立前可以先暫存的音訊段數（每段 100 ms）。
	liveBuffer = 600
	// liveFinalTimeout 是音訊結束後等最終結果的上限。
	liveFinalTimeout = 15 * time.Second
)

// Live 用專用的串流語音辨識（Live API）：按下就連線，音訊邊收邊送，
// 用 activityStart／activityEnd 標出一句話（按住說話），講話時回傳部分結果。
// 每次辨識都開一條新連線（約 0.2 秒），所以每次都能帶不同的熱詞。
type Live struct {
	Client     *genai.Client
	Model      string
	Language   string            // CLI 沒指定語系時用的（BCP-47）
	Codes      map[string]string // 語系 → Gemini 的代碼（例如 zh-TW → cmn-Hant-TW），沒對到的原樣送出
	Mode       genai.AudioTranscriptionConfigMode
	Vocabulary []string
	Version    string
	Log        *slog.Logger
}

// Info 實作 daemon.Backend。
func (l *Live) Info() wyoming.ASRProgram {
	p := wyoming.ASRProgram{
		Name:        LiveName,
		Attribution: attribution,
		Installed:   true,
		Description: "Gemini 串流語音辨識（Live API）",
		Version:     l.Version,
		Models: []wyoming.ASRModel{{
			Name:        l.Model,
			Attribution: attribution,
			Installed:   true,
			Languages:   []string{l.Language},
		}},
		SupportsTranscriptStreaming: true,
	}
	p.SetVAD(wyoming.VADNever) // 用手動模式，由 CLI 決定一句話何時結束
	return p
}

// language 是這次送給 Gemini 的代碼：CLI 指定的語系（沒有就用設定的）經過 Codes 換算
// （比對規則見 lang.Lookup）。Gemini 要 cmn-Hant-TW 才會輸出繁體，這種後端細節不該讓 CLI 知道。
func (l *Live) language(req daemon.Request) string {
	tag := req.Language
	if tag == "" {
		tag = l.Language
	}
	if code, ok := lang.Lookup(l.Codes, tag); ok {
		return code
	}
	return tag
}

// Start 實作 daemon.Backend。
func (l *Live) Start(ctx context.Context, req daemon.Request, send func(wyoming.Event)) daemon.Session {
	s := &liveSession{audio: make(chan []byte, liveBuffer), done: make(chan struct{})}
	go l.run(ctx, req, s, send)
	return s
}

type liveSession struct {
	audio    chan []byte
	endOnce  sync.Once
	done     chan struct{} // run 結束時關閉
	dropping atomic.Bool
}

func (s *liveSession) Write(pcm []byte) {
	select {
	case <-s.done: // 已經結束（例如出錯），丟掉
	case s.audio <- pcm:
	default:
		// 連線一直沒建立起來，暫存滿了；丟掉並由 run 回報錯誤。
		s.dropping.Store(true)
	}
}

func (s *liveSession) End() { s.endOnce.Do(func() { close(s.audio) }) }

func (l *Live) run(ctx context.Context, req daemon.Request, s *liveSession, send func(wyoming.Event)) {
	defer close(s.done)
	fail := func(err error) {
		if ctx.Err() != nil {
			return // CLI 已經斷線，沒有人要結果
		}
		err = describeError(err)
		l.Log.Error("辨識失敗", "err", err)
		send(wyoming.Error(err.Error()))
	}

	lang := l.language(req)
	sess, err := l.Client.Live.Connect(ctx, l.Model, &genai.LiveConnectConfig{
		ResponseModalities: []genai.Modality{genai.ModalityText},
		InputAudioTranscription: &genai.AudioTranscriptionConfig{
			LanguageCodes:    []string{lang},
			CustomVocabulary: hotwords(req, l.Vocabulary),
			Mode:             l.Mode,
		},
		RealtimeInputConfig: &genai.RealtimeInputConfig{
			AutomaticActivityDetection: &genai.AutomaticActivityDetection{Disabled: true},
		},
	})
	if err != nil {
		fail(err)
		return
	}
	defer func() { _ = sess.Close() }()

	// 接收：把伺服器的訊息轉成 Wyoming 事件，拿到最終結果就結束。
	var ended atomic.Bool
	result := make(chan error, 1)
	go func() {
		t := liveTranscript{smart: l.Mode == genai.AudioTranscriptionConfigModeSmart}
		for {
			msg, err := sess.Receive()
			if err != nil {
				result <- err
				return
			}
			events, done := t.handle(msg, ended.Load())
			for _, e := range events {
				send(e)
			}
			if done {
				l.Log.Debug("辨識完成", "language", lang, "text", t.text())
				result <- nil
				return
			}
		}
	}()

	// 送出：一句話的開始、音訊、結束。
	if err := sess.SendRealtimeInput(genai.LiveRealtimeInput{ActivityStart: &genai.ActivityStart{}}); err != nil {
		fail(err)
		return
	}
	for streaming := true; streaming; {
		select {
		case <-ctx.Done():
			return
		case err := <-result:
			// 音訊還沒送完，接收就結束了：只可能是連線出錯（最終結果要在 activityEnd 之後）。
			if err == nil {
				err = errors.New("與 Gemini 的連線意外結束")
			}
			fail(err)
			return
		case pcm, ok := <-s.audio:
			if !ok {
				streaming = false
				break
			}
			if err := sess.SendRealtimeInput(genai.LiveRealtimeInput{
				Audio: &genai.Blob{Data: pcm, MIMEType: "audio/pcm;rate=16000"},
			}); err != nil {
				fail(err)
				return
			}
		}
	}
	if s.dropping.Load() {
		fail(errors.New("連線太慢，部分音訊被丟棄"))
		return
	}
	ended.Store(true)
	if err := sess.SendRealtimeInput(genai.LiveRealtimeInput{ActivityEnd: &genai.ActivityEnd{}}); err != nil {
		fail(err)
		return
	}

	timer := time.NewTimer(liveFinalTimeout)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case err := <-result:
		if err != nil {
			fail(err)
		}
	case <-timer.C:
		fail(errors.New("等待 Gemini 的辨識結果逾時"))
	}
}

// liveTranscript 把 Live API 的訊息轉成 Wyoming 的串流事件。
//
// 逐字（VERBATIM）模式下，每段講完（停頓）會送一次 input_transcription，要接起來；
// SMART 模式的 input_transcription 是到目前為止的完整結果，要取代。
// interim_input_transcription 是目前這段的暫定結果。最終結果之後會送
// generation_complete，但只有在送出 activityEnd 之後才算整句結束（中途停頓也可能有）。
type liveTranscript struct {
	smart   bool
	final   []string
	interim string
	started bool   // 已送出 transcript-start
	last    string // 上一次送出的部分結果
}

func (t *liveTranscript) text() string { return strings.Join(t.final, "") }

func (t *liveTranscript) handle(msg *genai.LiveServerMessage, ended bool) (events []wyoming.Event, done bool) {
	sc := msg.ServerContent
	if sc == nil {
		return nil, false
	}
	if tr := sc.InputTranscription; tr != nil && tr.Text != "" {
		if t.smart {
			t.final = []string{tr.Text}
		} else {
			t.final = append(t.final, tr.Text)
		}
		t.interim = ""
		events = t.partial(events)
	}
	if tr := sc.InterimInputTranscription; tr != nil && tr.Text != "" {
		t.interim = tr.Text
		events = t.partial(events)
	}
	if ended && (sc.GenerationComplete || sc.TurnComplete) {
		if t.started {
			events = append(events, wyoming.Event{Type: "transcript-stop"})
		}
		return append(events, wyoming.Transcript(t.text())), true
	}
	return events, false
}

// partial 送出到目前為止的完整文字（Wyoming 1.11 起，每個 chunk 取代上一個）。
func (t *liveTranscript) partial(events []wyoming.Event) []wyoming.Event {
	text := t.text() + t.interim
	if text == t.last {
		return events
	}
	t.last = text
	if !t.started {
		t.started = true
		events = append(events, wyoming.Event{Type: "transcript-start"})
	}
	return append(events, wyoming.Event{Type: "transcript-chunk", Data: map[string]any{"text": text}})
}
