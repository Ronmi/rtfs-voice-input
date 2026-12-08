package gemini

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/binary"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"google.golang.org/genai"

	"git.ronmi.tw/ronmi/rtfs-voice-input/internal/daemon"
	"git.ronmi.tw/ronmi/rtfs-voice-input/internal/lang"
	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// UnaryName 是一般 API 版在 info 裡的名稱。
const UnaryName = "rtfs-voice-input-gemini"

// DefaultPrompt 是內建的台灣華語系統指令：一般聽寫的語境（實測比 launcher 語境好，見 docs/benchmarks.md）。
//
//go:embed prompt.txt
var DefaultPrompt string

// genericPrompt 是沒有對應 prompt 的語系用的通用系統指令，{language} 換成這次的語系。
//
//go:embed prompt-generic.txt
var genericPrompt string

// builtinPrompts 是內建的「語系 → 系統指令」，排在使用者設定的後面。
var builtinPrompts = map[string]string{"zh-TW": DefaultPrompt, "zh-Hant": DefaultPrompt}

// maxAudioBytes 是一次能送的音訊上限（5 分鐘）。inline 資料上限是 20 MB。
const maxAudioBytes = 5 * 60 * wyoming.Rate * wyoming.Width * wyoming.Channels

// Unary 用一般 API（generateContent）辨識：收完整段音訊，連同 prompt 一起送出。
type Unary struct {
	Client   *genai.Client
	Model    string
	Language string              // CLI 沒指定語系時用的（BCP-47）
	Prompts  map[string]string   // 使用者設定的「語系 → 系統指令」，優先於內建的
	Thinking genai.ThinkingLevel // 空字串代表不設定
	Version  string
	Log      *slog.Logger
}

// Info 實作 daemon.Backend。
func (u *Unary) Info() wyoming.ASRProgram {
	p := wyoming.ASRProgram{
		Name:        UnaryName,
		Attribution: attribution,
		Installed:   true,
		Description: "Gemini 一般 API 語音辨識（自訂 prompt）",
		Version:     u.Version,
		Models: []wyoming.ASRModel{{
			Name:        u.Model,
			Attribution: attribution,
			Installed:   true,
			Languages:   []string{u.Language},
		}},
	}
	p.SetVAD(wyoming.VADNever) // 收完整段音訊才送出，不會自己判斷講完
	return p
}

// Start 實作 daemon.Backend。
func (u *Unary) Start(ctx context.Context, req daemon.Request, send func(wyoming.Event)) daemon.Session {
	return &unarySession{u: u, ctx: ctx, req: req, send: send}
}

type unarySession struct {
	u    *Unary
	ctx  context.Context
	req  daemon.Request
	send func(wyoming.Event)

	mu       sync.Mutex
	pcm      bytes.Buffer
	tooLong  bool
	finished bool
}

func (s *unarySession) Write(pcm []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pcm.Len()+len(pcm) > maxAudioBytes {
		s.tooLong = true
		return
	}
	s.pcm.Write(pcm)
}

func (s *unarySession) End() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return
	}
	s.finished = true
	if s.tooLong {
		s.send(wyoming.Error("錄音太長（Gemini 一般 API 上限 5 分鐘）"))
		return
	}
	go s.recognize(s.pcm.Bytes())
}

func (s *unarySession) recognize(pcm []byte) {
	u := s.u
	cfg := &genai.GenerateContentConfig{SystemInstruction: genai.NewContentFromText(u.prompt(s.req), genai.RoleUser)}
	if u.Thinking != "" {
		cfg.ThinkingConfig = &genai.ThinkingConfig{ThinkingLevel: u.Thinking}
	}
	contents := []*genai.Content{{Role: genai.RoleUser, Parts: []*genai.Part{genai.NewPartFromBytes(wav(pcm), "audio/wav")}}}
	resp, err := u.Client.Models.GenerateContent(s.ctx, u.Model, contents, cfg)
	if err != nil {
		if s.ctx.Err() != nil {
			return // CLI 已經斷線，沒有人要結果
		}
		err = describeError(err)
		u.Log.Error("辨識失敗", "err", err)
		s.send(wyoming.Error(err.Error()))
		return
	}
	text := strings.TrimSpace(resp.Text())
	u.Log.Debug("辨識完成", "language", u.language(s.req), "text", text)
	s.send(wyoming.Transcript(text))
}

// language 是這次的語系：CLI 指定的，沒有就用設定的。
func (u *Unary) language(req daemon.Request) string {
	if req.Language != "" {
		return req.Language
	}
	return u.Language
}

// prompt 是這次語系的系統指令：使用者設定的、內建的、通用的依序找（比對規則見 lang.Lookup）。
// 請求帶了熱詞時附在後面（只當提示，避免硬套，見 docs/benchmarks.md）。
func (u *Unary) prompt(req daemon.Request) string {
	language := u.language(req)
	p, ok := lang.Lookup(u.Prompts, language)
	if !ok {
		p, ok = lang.Lookup(builtinPrompts, language)
	}
	if !ok {
		p = strings.ReplaceAll(genericPrompt, "{language}", language)
	}
	words := hotwords(req, nil)
	if len(words) == 0 {
		return p
	}
	p = strings.TrimRight(p, "\n")
	if lang.Match([]string{"zh"}, language) {
		return fmt.Sprintf("%s\n\n使用者提供的常用詞，只有確實聽到時才用，聽起來不像就照實際聽到的寫，不要硬套：%s。",
			p, strings.Join(words, "、"))
	}
	return fmt.Sprintf("%s\n\nWords the user often says. Use them only when you actually hear them; if it does not sound like one, write what you hear instead of forcing a match: %s.",
		p, strings.Join(words, ", "))
}

// wav 把 16 kHz、16-bit、單聲道的 PCM 包成 wav（一般 API 沒有明確支援原始 PCM）。
func wav(pcm []byte) []byte {
	const byteRate = wyoming.Rate * wyoming.Width * wyoming.Channels
	var b bytes.Buffer
	b.Grow(44 + len(pcm))
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	w(uint32(36 + len(pcm))) //nolint:gosec // 長度受 maxAudioBytes 限制
	b.WriteString("WAVEfmt ")
	w(uint32(16))
	w(uint16(1)) // PCM
	w(uint16(wyoming.Channels))
	w(uint32(wyoming.Rate))
	w(uint32(byteRate))
	w(uint16(wyoming.Width * wyoming.Channels))
	w(uint16(wyoming.Width * 8))
	b.WriteString("data")
	w(uint32(len(pcm))) //nolint:gosec // 長度受 maxAudioBytes 限制
	b.Write(pcm)
	return b.Bytes()
}
