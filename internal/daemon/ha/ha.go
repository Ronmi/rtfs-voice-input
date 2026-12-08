// Package ha 是轉接 Home Assistant 語音辨識的 daemon：對 CLI 講 Wyoming 子集，
// 對 HA 用 REST API（POST /api/stt/<entity>），音訊邊收邊上傳。
package ha

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"

	"git.ronmi.tw/ronmi/rtfs-voice-input/internal/daemon"
	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// Name 是這個 daemon 在 info 裡的名稱；CLI 靠 rtfs-voice-input 開頭認出自己人並比對版本。
const Name = "rtfs-voice-input-ha"

// Config 是 HA daemon 的設定。
type Config struct {
	URL      string // HA 的網址，例如 http://homeassistant.local:8123
	Token    string // long-lived access token
	Entity   string // STT entity id，例如 stt.home_assistant_cloud
	Language string // CLI 沒指定語言時使用
	// VAD 表示 HA 那端的引擎會自己判斷講完（例如 HA Cloud 的 STT v2），
	// 讓 CLI 可以用 listen --vad。
	VAD     bool
	Version string
	Client  *http.Client
	Log     *slog.Logger
}

// Validate 檢查必要的設定。
func (c *Config) Validate() error {
	var missing []string
	if c.URL == "" {
		missing = append(missing, "ha-url")
	}
	if c.Token == "" {
		missing = append(missing, "ha-token")
	}
	if c.Entity == "" {
		missing = append(missing, "ha-entity")
	}
	if len(missing) > 0 {
		return fmt.Errorf("缺少設定：%s", strings.Join(missing, "、"))
	}
	c.URL = strings.TrimRight(c.URL, "/")
	return nil
}

// Info 實作 daemon.Backend。
func (c *Config) Info() wyoming.ASRProgram {
	attr := wyoming.Attribution{Name: "Home Assistant", URL: "https://www.home-assistant.io/"}
	p := wyoming.ASRProgram{
		Name:        Name,
		Attribution: attr,
		Installed:   true,
		Description: "Home Assistant 語音辨識轉接",
		Version:     c.Version,
		Models: []wyoming.ASRModel{{
			Name:        c.Entity,
			Attribution: attr,
			Installed:   true,
			Languages:   []string{c.Language},
		}},
	}
	// 引擎會不會自己判斷講完只能靠設定（HA 的 REST API 查不到，見 docs/research/ha-stt-api.md）。
	// 開了就是一定會：STT v2 的 endpointing 固定開啟，不能每次要求。
	if c.VAD {
		p.SetVAD(wyoming.VADAlways)
	} else {
		p.SetVAD(wyoming.VADNever)
	}
	return p
}

// Handle 處理一條 CLI 的連線。
func (c *Config) Handle(ctx context.Context, conn net.Conn) {
	daemon.Handle(ctx, conn, c, c.Log)
}

// Start 實作 daemon.Backend：開始上傳給 HA，音訊邊收邊送。
func (c *Config) Start(ctx context.Context, req daemon.Request, send func(wyoming.Event)) daemon.Session {
	lang := req.Language
	if lang == "" {
		lang = c.Language
	}
	pr, pw := io.Pipe()
	go c.recognize(ctx, lang, pr, send)
	return session{pw}
}

// session 把音訊寫進送往 HA 的請求內容。
type session struct{ body *io.PipeWriter }

func (s session) Write(pcm []byte) {
	// HA 提早回結果（引擎自己判斷講完）之後 recognize 會關掉讀取端，寫入就會失敗；
	// 剩下的音訊直接丟掉。
	_, _ = s.body.Write(pcm)
}

func (s session) End() { _ = s.body.Close() }

// sttResult 是 HA 回傳的 SpeechResult。
type sttResult struct {
	Text   *string `json:"text"`
	Result string  `json:"result"`
}

// recognize 把 audio 串流上傳給 HA，把結果（或錯誤）寫回 CLI。
func (c *Config) recognize(ctx context.Context, language string, audio *io.PipeReader, send func(wyoming.Event)) {
	// 結束後關掉 audio，讓還在寫入的 audio-chunk 不會卡住。
	defer func() { _ = audio.Close() }()

	text, err := c.post(ctx, language, audio)
	if err != nil {
		if ctx.Err() != nil {
			return // CLI 已經斷線，沒有人要結果
		}
		c.Log.Error("辨識失敗", "err", err)
		send(wyoming.Error(err.Error()))
		return
	}
	c.Log.Debug("辨識完成", "language", language, "text", text)
	send(wyoming.Transcript(text))
}

func (c *Config) post(ctx context.Context, language string, audio io.Reader) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"/api/stt/"+c.Entity, audio)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	// 送的是原始 PCM；HA 的 assist pipeline 也是這樣送，format=wav 只是 HA 對 PCM 的稱呼。
	req.Header.Set("X-Speech-Content", fmt.Sprintf(
		"format=wav; codec=pcm; sample_rate=%d; bit_rate=%d; channel=%d; language=%s",
		wyoming.Rate, wyoming.Width*8, wyoming.Channels, language))

	resp, err := c.Client.Do(req)
	if err != nil {
		return "", fmt.Errorf("連不到 Home Assistant：%w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("呼叫 Home Assistant 失敗，回應 %s：%s", resp.Status, strings.TrimSpace(string(msg)))
	}
	var res sttResult
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return "", fmt.Errorf("無法解析 Home Assistant 的回應：%w", err)
	}
	if res.Result != "success" {
		return "", errors.New("辨識失敗，Home Assistant 回報 error（詳情見 HA 的 log）")
	}
	if res.Text == nil {
		return "", nil
	}
	return *res.Text, nil
}
