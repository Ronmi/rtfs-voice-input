// Package wyoming 實作 Wyoming 協定（OHF-Voice/wyoming，依 1.12 的語意）中
// 語音辨識用得到的子集：訊息的讀寫，以及會用到的事件資料。
package wyoming

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
)

// Version 是寫進 header 的協定版本，標明我們依據的語意。
const Version = "1.12.0"

// 音訊格式固定為 16 kHz、16-bit、單聲道 PCM；後端要別的格式由 daemon 自己轉。
const (
	Rate     = 16000
	Width    = 2
	Channels = 1
	// ChunkBytes 是每個 audio-chunk 的大小（100 ms）。
	ChunkBytes = Rate * Width * Channels / 10
)

// Event 是一則 Wyoming 訊息。
type Event struct {
	Type    string
	Data    map[string]any
	Payload []byte
}

type header struct {
	Type          string         `json:"type"`
	Data          map[string]any `json:"data,omitempty"`
	DataLength    int            `json:"data_length,omitempty"`
	PayloadLength int            `json:"payload_length,omitempty"`
	Version       string         `json:"version,omitempty"`
}

// Write 寫出一則訊息。跟官方實作一樣，data 放在 header 之後的獨立區段，
// header 只帶 data_length。
func Write(w io.Writer, e Event) error {
	h := header{Type: e.Type, Version: Version, PayloadLength: len(e.Payload)}
	var data []byte
	if len(e.Data) > 0 {
		var err error
		if data, err = json.Marshal(e.Data); err != nil {
			return err
		}
		h.DataLength = len(data)
	}
	line, err := json.Marshal(h)
	if err != nil {
		return err
	}
	buf := make([]byte, 0, len(line)+1+len(data)+len(e.Payload))
	buf = append(buf, line...)
	buf = append(buf, '\n')
	buf = append(buf, data...)
	buf = append(buf, e.Payload...)
	_, err = w.Write(buf)
	return err
}

// Read 讀一則訊息。header 裡直接帶的 data 會跟其後 data_length 區段的內容合併，
// 後者優先（同官方實作）。
func Read(r *bufio.Reader) (Event, error) {
	line, err := r.ReadBytes('\n')
	if err != nil {
		if err == io.EOF && len(line) > 0 {
			err = io.ErrUnexpectedEOF
		}
		return Event{}, err
	}
	var h header
	if err := json.Unmarshal(line, &h); err != nil {
		return Event{}, fmt.Errorf("無法解析 Wyoming header：%w", err)
	}
	if h.Type == "" {
		return Event{}, errors.New("header 缺少 type")
	}
	e := Event{Type: h.Type, Data: h.Data}
	if e.Data == nil {
		e.Data = map[string]any{}
	}
	if h.DataLength > 0 {
		buf := make([]byte, h.DataLength)
		if _, err := io.ReadFull(r, buf); err != nil {
			return Event{}, err
		}
		var extra map[string]any
		if err := json.Unmarshal(buf, &extra); err != nil {
			return Event{}, fmt.Errorf("無法解析 Wyoming data：%w", err)
		}
		maps.Copy(e.Data, extra)
	}
	if h.PayloadLength > 0 {
		e.Payload = make([]byte, h.PayloadLength)
		if _, err := io.ReadFull(r, e.Payload); err != nil {
			return Event{}, err
		}
	}
	return e, nil
}

// Decode 把事件的 data 轉成指定的結構。
func (e Event) Decode(v any) error {
	b, err := json.Marshal(e.Data)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// Info 是 info 事件裡的語音辨識部分。欄位照官方的 AsrProgram／AsrModel，
// 官方 client 解析時需要這些欄位都在。
type Info struct {
	ASR []ASRProgram `json:"asr"`
}

// Attribution 是程式或模型的出處。
type Attribution struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// ASRModel 是語音辨識程式提供的一個模型。
type ASRModel struct {
	Name        string      `json:"name"`
	Attribution Attribution `json:"attribution"`
	Installed   bool        `json:"installed"`
	Description string      `json:"description"`
	Version     string      `json:"version"`
	Languages   []string    `json:"languages"`
}

// ASRProgram 是 info 裡的一個語音辨識程式。
type ASRProgram struct {
	Name                        string      `json:"name"`
	Attribution                 Attribution `json:"attribution"`
	Installed                   bool        `json:"installed"`
	Description                 string      `json:"description"`
	Version                     string      `json:"version"`
	Models                      []ASRModel  `json:"models"`
	SupportsTranscriptStreaming bool        `json:"supports_transcript_streaming"`
	// 官方預設為 true；用指標分辨「沒寫」與「寫了 false」。
	RequiresExternalVAD *bool `json:"requires_external_vad"`
	// RtfsVAD 是我們自己的 daemon 額外宣告的 VAD 能力（Wyoming 沒有的欄位，
	// 別人的 client 會忽略）。用 SetVAD 設定，用 VAD 讀取。
	RtfsVAD VADMode `json:"rtfs_vad,omitempty"`
}

// VADMode 是 daemon 會不會自己判斷講完（會送 voice-stopped 或提早回結果）。
// requires_external_vad 只分得出「不會」與「會」，分不出「要求了才會」。
type VADMode string

const (
	// VADNever：不會自己判斷講完，要等 CLI 送 audio-stop。
	VADNever VADMode = "never"
	// VADOptional：要求了才會（要求的方式等第一個這種 daemon 出現時再定）。
	VADOptional VADMode = "optional"
	// VADAlways：一定會，按住說話也可能被提前結束（例如 HA Cloud STT v2）。
	VADAlways VADMode = "always"
)

// SetVAD 宣告 VAD 能力，同時設好 requires_external_vad，讓別人的 client 也看得懂。
func (p *ASRProgram) SetVAD(m VADMode) {
	requires := m != VADAlways
	p.RequiresExternalVAD = &requires
	p.RtfsVAD = m
}

// VAD 回傳 daemon 的 VAD 能力。沒有 rtfs_vad 的（別人的 Wyoming server）退回看
// requires_external_vad：明確寫 false 的當成 always，因為 Wyoming 沒有要求開
// VAD 的標準管道，會自己判斷講完的 server 通常是固定開著（例如開了
// --vad-endpointing 的 wyoming-faster-whisper）；沒寫或 true 是 never。
func (p ASRProgram) VAD() VADMode {
	switch p.RtfsVAD {
	case VADNever, VADOptional, VADAlways:
		return p.RtfsVAD
	}
	if p.RequiresExternalVAD != nil && !*p.RequiresExternalVAD {
		return VADAlways
	}
	return VADNever
}

// Event 把 Info 轉成 info 事件。
func (i Info) Event() (Event, error) {
	b, err := json.Marshal(i)
	if err != nil {
		return Event{}, err
	}
	var data map[string]any
	if err := json.Unmarshal(b, &data); err != nil {
		return Event{}, err
	}
	return Event{Type: "info", Data: data}, nil
}

// Transcribe 建立 transcribe 事件；language 為空時交給後端決定。
// intent 是 rtfs 給的情境（例如 launcher），放在標準欄位 context 的 intent；
// 為空時不送，daemon 用預設。
func Transcribe(language, intent string) Event {
	data := map[string]any{}
	if language != "" {
		data["language"] = language
	}
	if intent != "" {
		data["context"] = map[string]any{"intent": intent}
	}
	return Event{Type: "transcribe", Data: data}
}

func audioFormat() map[string]any {
	return map[string]any{"rate": Rate, "width": Width, "channels": Channels}
}

// AudioStart 建立 audio-start 事件。
func AudioStart() Event {
	d := audioFormat()
	d["timestamp"] = 0
	return Event{Type: "audio-start", Data: d}
}

// AudioChunk 建立 audio-chunk 事件；ms 是這段音訊開頭的時間。
func AudioChunk(pcm []byte, ms int64) Event {
	d := audioFormat()
	d["timestamp"] = ms
	return Event{Type: "audio-chunk", Data: d, Payload: pcm}
}

// AudioStop 建立 audio-stop 事件；ms 是音訊的總長度。
func AudioStop(ms int64) Event {
	return Event{Type: "audio-stop", Data: map[string]any{"timestamp": ms}}
}

// AudioFormat 是 audio-start／audio-chunk 帶的音訊格式。
type AudioFormat struct {
	Rate     int `json:"rate"`
	Width    int `json:"width"`
	Channels int `json:"channels"`
}

// IsStandard 表示是我們固定使用的 16 kHz、16-bit、單聲道。
func (f AudioFormat) IsStandard() bool {
	return f.Rate == Rate && f.Width == Width && f.Channels == Channels
}

// Transcript 建立 transcript 事件（最終結果）。
func Transcript(text string) Event {
	return Event{Type: "transcript", Data: map[string]any{"text": text}}
}

// Error 建立 error 事件。
func Error(text string) Event {
	return Event{Type: "error", Data: map[string]any{"text": text}}
}

// ParseURI 把 tcp://主機:埠 轉成 net 套件用的「主機:埠」。只支援 TCP。
func ParseURI(uri string) (string, error) {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "tcp" || u.Host == "" {
		return "", fmt.Errorf("位址格式錯誤（應為 tcp://主機:埠）：%s", uri)
	}
	return u.Host, nil
}

// Text 取出 transcript、transcript-chunk、error 事件的 text 欄位。
func (e Event) Text() string {
	s, _ := e.Data["text"].(string)
	return s
}
