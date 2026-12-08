package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// 紀錄的格式見 docs/log.md，為什麼這樣設計見 INTENT.md「紀錄」。

const wavHeaderSize = 44

// logEntry 是紀錄檔（每月一個 JSONL）裡的一行。
type logEntry struct {
	Type       string     `json:"type"`
	ID         string     `json:"id"`
	Time       string     `json:"time"`
	Language   string     `json:"language,omitempty"`
	Intent     string     `json:"intent,omitempty"`
	Audio      string     `json:"audio"`
	DurationMS int64      `json:"duration_ms"`
	LatencyMS  *int64     `json:"latency_ms,omitempty"`
	Backend    logBackend `json:"backend"`
	Raw        *string    `json:"raw,omitempty"`
	Text       *string    `json:"text,omitempty"`
	Error      string     `json:"error,omitempty"`
}

type logBackend struct {
	URI     string `json:"uri"`
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Model   string `json:"model,omitempty"`
}

// utteranceLog 記下一次 listen 的錄音與結果。寫紀錄失敗只在 stderr 警告，
// 不影響辨識。
type utteranceLog struct {
	dir   string
	start time.Time
	entry logEntry

	mu       sync.Mutex // 音訊由 run 的讀取 goroutine 寫入，可能在 finish 之後還在寫
	wav      *os.File   // 暫存檔，finish 時改名
	size     int64
	writeErr error
	audioEnd time.Time
	doneAt   time.Time
	closed   bool
}

// defaultLogDir 是 $XDG_DATA_HOME/rtfs-voice-input/log。
func defaultLogDir() (string, error) {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, appName, "log"), nil
}

// newUtteranceLog 依設定開始一筆紀錄；沒開紀錄時回傳 nil。
func newUtteranceLog(uri string, p wyoming.ASRProgram) (*utteranceLog, error) {
	if !config.GetBool("log") {
		return nil, nil
	}
	dir := config.GetString("log-dir")
	if dir == "" {
		var err error
		if dir, err = defaultLogDir(); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, ".rec-*.wav")
	if err != nil {
		return nil, err
	}
	if _, err := f.Write(make([]byte, wavHeaderSize)); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return nil, err
	}
	b := logBackend{URI: uri, Name: p.Name, Version: p.Version}
	for _, m := range p.Models {
		if m.Installed {
			b.Model = m.Name
			break
		}
	}
	return &utteranceLog{
		dir:   dir,
		start: time.Now(),
		wav:   f,
		entry: logEntry{
			Type:     "result",
			Language: config.GetString("language"),
			Intent:   config.GetString("intent"),
			Backend:  b,
		},
	}, nil
}

// tee 讓讀到的音訊同時寫進紀錄，並記下音訊結束的時間。
func (l *utteranceLog) tee(r io.Reader) io.Reader { return &logReader{r: r, l: l} }

type logReader struct {
	r io.Reader
	l *utteranceLog
}

func (t *logReader) Read(b []byte) (int, error) {
	n, err := t.r.Read(b)
	t.l.mu.Lock()
	defer t.l.mu.Unlock()
	if n > 0 && !t.l.closed && t.l.writeErr == nil {
		var w int
		w, t.l.writeErr = t.l.wav.Write(b[:n])
		t.l.size += int64(w)
	}
	if err != nil && t.l.audioEnd.IsZero() {
		t.l.audioEnd = time.Now()
	}
	return n, err
}

// observe 包住 emit：記下 done 的原始結果（後處理前）與送出的結果。
func (l *utteranceLog) observe(post func(func(map[string]any) error) func(map[string]any) error, next func(map[string]any) error) func(map[string]any) error {
	final := post(func(m map[string]any) error {
		if m["event"] == "done" {
			l.mu.Lock()
			l.doneAt = time.Now()
			l.mu.Unlock()
			text, _ := m["text"].(string)
			l.entry.Text = &text
			l.entry.ID, _ = m["id"].(string)
		}
		return next(m)
	})
	return func(m map[string]any) error {
		if m["event"] == "done" {
			raw, _ := m["text"].(string)
			l.entry.Raw = &raw
		}
		return final(m)
	}
}

// finish 在 run 結束後寫入紀錄。runErr 是 run 的結果：取消的不記；
// 失敗的也記（保留錄音，日後可以重新辨識）；沒錄到聲音的不記。
func (l *utteranceLog) finish(runErr error) {
	if err := l.write(runErr); err != nil {
		warnf("寫入紀錄失敗：%v", err)
	}
}

func (l *utteranceLog) write(runErr error) error {
	l.mu.Lock()
	l.closed = true
	size, writeErr, audioEnd, doneAt := l.size, l.writeErr, l.audioEnd, l.doneAt
	l.mu.Unlock()

	tmp := l.wav.Name()
	if errors.Is(runErr, errCanceled) || size == 0 {
		_ = l.wav.Close()
		return os.Remove(tmp)
	}
	if writeErr != nil {
		_ = l.wav.Close()
		_ = os.Remove(tmp)
		return writeErr
	}
	if _, err := l.wav.WriteAt(wavHeader(size), 0); err != nil {
		_ = l.wav.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := l.wav.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}

	e := l.entry
	if e.ID == "" {
		e.ID = newID()
	}
	month := e.ID[0:4] + "-" + e.ID[4:6]
	e.Audio = filepath.Join(month, e.ID+".wav")
	e.Time = l.start.Format(time.RFC3339)
	e.DurationMS = size * 1000 / (wyoming.Rate * wyoming.Width * wyoming.Channels)
	if !audioEnd.IsZero() && !doneAt.IsZero() {
		ms := doneAt.Sub(audioEnd).Milliseconds()
		e.LatencyMS = &ms
	}
	if runErr != nil {
		e.Error = runErr.Error()
	}

	if err := os.MkdirAll(filepath.Join(l.dir, month), 0o700); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, filepath.Join(l.dir, e.Audio)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return appendLogLine(filepath.Join(l.dir, month+".jsonl"), e)
}

// appendLogLine 在 JSONL 檔尾加一行。O_APPEND 加上一次寫完一行，兩個 listen
// 同時寫也不會互相覆蓋。
func appendLogLine(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600) //nolint:gosec // 路徑來自使用者的設定
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		_ = f.Close()
		return fmt.Errorf("寫入 %s：%w", path, err)
	}
	return f.Close()
}

// wavHeader 是 16 kHz、16-bit、單聲道 PCM 的 wav 檔頭。
func wavHeader(dataSize int64) []byte {
	h := make([]byte, wavHeaderSize)
	le := binary.LittleEndian
	copy(h[0:], "RIFF")
	le.PutUint32(h[4:], uint32(36+dataSize)) //nolint:gosec // 一段錄音不會超過 4 GB
	copy(h[8:], "WAVEfmt ")
	le.PutUint32(h[16:], 16)
	le.PutUint16(h[20:], 1) // PCM
	le.PutUint16(h[22:], wyoming.Channels)
	le.PutUint32(h[24:], wyoming.Rate)
	le.PutUint32(h[28:], wyoming.Rate*wyoming.Width*wyoming.Channels)
	le.PutUint16(h[32:], wyoming.Width*wyoming.Channels)
	le.PutUint16(h[34:], wyoming.Width*8)
	copy(h[36:], "data")
	le.PutUint32(h[40:], uint32(dataSize)) //nolint:gosec // 同上
	return h
}
