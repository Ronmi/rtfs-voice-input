package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"git.ronmi.tw/ronmi/rtfs-voice-input/internal/postprocess"
	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

// stdoutMu 讓不同 goroutine 輸出的事件不會交錯（recording 由讀音訊的 goroutine 送出）。
var stdoutMu sync.Mutex

// emitJSON 輸出一行 listen 事件到 stdout（給 rtfs 的介面）。
func emitJSON(m map[string]any) error {
	stdoutMu.Lock()
	defer stdoutMu.Unlock()
	enc := json.NewEncoder(os.Stdout)
	enc.SetEscapeHTML(false)
	return enc.Encode(m)
}

// addRequestFlags 加上每次辨識的參數，listen 與 transcribe 共用。
func addRequestFlags(cmd *cobra.Command) {
	cmd.Flags().String("language", "", "語言（BCP-47，例如 zh-TW）；不指定時由後端決定")
	cmd.Flags().String("intent", "", "使用者現在在做什麼（例如 launcher），各 daemon 自己決定怎麼用；不指定時用預設")
}

// recordingEvent 是 listen 的 recording 事件。autostop 表示這次錄音可能不等
// stop 就結束（daemon 判斷講完）：always 的 daemon 不管有沒有 --vad 都可能
// 提前結束。optional 的日後要看這次有沒有要求它開 VAD。
func recordingEvent(p wyoming.ASRProgram) map[string]any {
	return map[string]any{"event": "recording", "autostop": p.VAD() == wyoming.VADAlways}
}

// transcribeEvent 依參數建立這次辨識的 transcribe 事件。
func transcribeEvent() wyoming.Event {
	return wyoming.Transcribe(config.GetString("language"), config.GetString("intent"))
}

// newPostprocess 依設定檔的 postprocess 建立這次語系用的後處理；沒有設定就不做後處理。
func newPostprocess() (postprocess.Pipeline, error) {
	var specs []postprocess.Spec
	if err := config.UnmarshalKey("postprocess", &specs); err != nil {
		return nil, fmt.Errorf("設定 postprocess 的格式錯誤：%w", err)
	}
	return postprocess.Build(specs, config.GetString("language"))
}

// postprocessed 包裝 emit：partial 與 done 的 text 先經過後處理。
func postprocessed(p postprocess.Pipeline, emit func(map[string]any) error) func(map[string]any) error {
	return func(m map[string]any) error {
		if text, ok := m["text"].(string); ok {
			out, err := p.Apply(text)
			if err != nil {
				warnf("%v", err)
			}
			m["text"] = out
		}
		return emit(m)
	}
}

func newListenCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "listen",
		Short: "錄音並辨識；stdin 收 stop／cancel（錄音中 EOF 視同 cancel），stdout 輸出 JSON 事件",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			post, err := newPostprocess()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			conn, r, p, err := connect(ctx, config.GetString("uri"))
			if err != nil {
				return err
			}
			defer conn.Close()
			if config.GetBool("vad") {
				if err := checkVAD(p); err != nil {
					return err
				}
			}

			rec, err := startRecorder(ctx)
			if err != nil {
				return err
			}
			defer rec.Close()

			cmds := make(chan string)
			go func() {
				s := bufio.NewScanner(os.Stdin)
				for s.Scan() {
					if line := strings.TrimSpace(s.Text()); line != "" {
						cmds <- line
					}
				}
				// 讀取錯誤也當成 EOF：rtfs 那端已經不在了。
				close(cmds)
			}()

			// 讀到第一段音訊才送 recording：pw-record 啟動到真的有音訊約 0.2 秒，
			// rtfs 看到這個事件才顯示「錄音中」，跟實際狀態一致。
			audio := onFirstRead(rec, func() {
				if err := emitJSON(recordingEvent(p)); err != nil {
					warnf("輸出 recording 失敗：%v", err)
				}
			})
			emit := postprocessed(post, emitJSON)
			lg, err := newUtteranceLog(config.GetString("uri"), p)
			if err != nil {
				warnf("無法寫入紀錄，這次不記：%v", err)
			}
			if lg != nil {
				audio = lg.tee(audio)
				emit = lg.observe(func(next func(map[string]any) error) func(map[string]any) error {
					return postprocessed(post, next)
				}, emitJSON)
			}
			err = run(ctx, conn, r, transcribeEvent(), audio, rec.Stop, cmds, emit)
			if lg != nil {
				// done 已經送出，rtfs 不用等紀錄寫完。
				lg.finish(err)
			}
			return err
		},
	}
	addRequestFlags(cmd)
	cmd.Flags().Bool("vad", false, "由 daemon 判斷講完就自動停止錄音")
	return cmd
}

func newTranscribeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "transcribe FILE.wav",
		Short: "測試用：把 16 kHz、16-bit、單聲道的 wav 送去辨識",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			post, err := newPostprocess()
			if err != nil {
				return err
			}
			pcm, err := readWAV(args[0])
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			conn, r, _, err := connect(ctx, config.GetString("uri"))
			if err != nil {
				return err
			}
			defer conn.Close()
			var audio io.Reader = bytes.NewReader(pcm)
			if config.GetBool("realtime") {
				audio = newPacedReader(ctx, audio)
			}
			return run(ctx, conn, r, transcribeEvent(), audio, func() {}, nil, postprocessed(post, emitJSON))
		},
	}
	addRequestFlags(cmd)
	cmd.Flags().Bool("realtime", false, "照實際說話的速度送出音訊（模擬麥克風，用來量串流後端講完後還要等多久）")
	return cmd
}

func newStatusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "查詢 daemon 能不能用與它的能力，stdout 輸出一行 JSON",
		Long: `連上 daemon 握手後就結束，不錄音、不會讓後端開始準備。
連不上、版本不符也是 exit 0，以 "ok": false 與 "error" 表示；
遠端 daemon 連不上時最久約 8 秒（連線 3 秒加握手 5 秒）。`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return emitJSON(status(cmd.Context(), config.GetString("uri")))
		},
	}
}

// status 產生 status 指令的輸出。
func status(ctx context.Context, uri string) map[string]any {
	conn, _, p, err := connect(ctx, uri)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}
	}
	_ = conn.Close() // 只是查詢，關閉失敗不影響結果
	return map[string]any{
		"ok":        true,
		"name":      p.Name,
		"vad":       p.VAD(),
		"streaming": p.SupportsTranscriptStreaming,
	}
}
