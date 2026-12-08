package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"google.golang.org/genai"

	"git.ronmi.tw/ronmi/rtfs-voice-input/internal/daemon"
	"git.ronmi.tw/ronmi/rtfs-voice-input/internal/daemon/gemini"
	"git.ronmi.tw/ronmi/rtfs-voice-input/internal/daemon/ha"
)

func newDaemonCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "daemon",
		Short: "語音辨識 daemon（由 systemd user unit 啟動）",
	}
	cmd.PersistentFlags().Bool("debug", false, "輸出除錯用的 log（含辨識結果）")
	cmd.AddCommand(newDaemonHACmd(), newDaemonGeminiCmd(), newDaemonGeminiLiveCmd())
	return cmd
}

// newLogger 建立 daemon 用的 log；寫到 stderr 由 journald 收，所以不帶時間。
func newLogger() *slog.Logger {
	level := slog.LevelInfo
	if config.GetBool("debug") {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	}))
}

// serve 取得 socket 並開始接受連線。
func serve(cmd *cobra.Command, log *slog.Logger, handle func(context.Context, net.Conn)) error {
	ctx := cmd.Context()
	l, err := daemon.Listen(ctx, config.GetString("uri"))
	if err != nil {
		return err
	}
	return daemon.Serve(ctx, l, log, handle)
}

// serveBackend 用共用的 Wyoming 流程接上一個後端。
func serveBackend(cmd *cobra.Command, log *slog.Logger, b daemon.Backend) error {
	return serve(cmd, log, func(ctx context.Context, conn net.Conn) { daemon.Handle(ctx, conn, b, log) })
}

const geminiKeyHelp = "API key 只能放設定檔的 gemini-api-key 或環境變數 RTFS_VOICE_INPUT_GEMINI_API_KEY"

func newDaemonGeminiCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gemini",
		Short: "Gemini 一般 API：收完整段音訊再連同 prompt 送出（" + geminiKeyHelp + "）",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			log := newLogger()
			client, err := gemini.NewClient(cmd.Context(), config.GetString("gemini-api-key"), "")
			if err != nil {
				return err
			}
			prompts := map[string]string{}
			for language, path := range config.GetStringMapString("gemini-prompts") {
				b, err := os.ReadFile(path) //nolint:gosec // 讀使用者設定的檔案
				if err != nil {
					return fmt.Errorf("讀取 %s 的 prompt 失敗：%w", language, err)
				}
				prompts[language] = string(b)
			}
			return serveBackend(cmd, log, &gemini.Unary{
				Client:   client,
				Model:    config.GetString("gemini-model"),
				Language: config.GetString("gemini-language"),
				Prompts:  prompts,
				Thinking: genai.ThinkingLevel(strings.ToUpper(config.GetString("gemini-thinking"))),
				Version:  version,
				Log:      log,
			})
		},
	}
	f := cmd.Flags()
	f.String("gemini-model", "gemini-3.5-flash-lite", "模型")
	f.String("gemini-language", "zh-TW", "CLI 沒指定語系時用的語系（BCP-47）")
	f.StringToString("gemini-prompts", nil, "語系 → 系統指令的檔案（例如 ja=/path/ja.txt）；沒對到的語系用內建的（台灣華語，或帶入語系的通用 prompt）")
	f.String("gemini-thinking", "", "思考程度（minimal、low……）；不設定時用模型的預設")
	return cmd
}

func newDaemonGeminiLiveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "gemini-live",
		Short: "Gemini 串流語音辨識（Live API）：邊收邊送，講話時有部分結果（" + geminiKeyHelp + "）",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			log := newLogger()
			client, err := gemini.NewClient(cmd.Context(), config.GetString("gemini-api-key"), "")
			if err != nil {
				return err
			}
			var mode genai.AudioTranscriptionConfigMode
			switch m := strings.ToLower(config.GetString("gemini-live-mode")); m {
			case "verbatim":
				mode = genai.AudioTranscriptionConfigModeVerbatim
			case "smart":
				mode = genai.AudioTranscriptionConfigModeSmart
			default:
				return fmt.Errorf("gemini-live-mode 只能是 verbatim 或 smart：%q", m)
			}
			return serveBackend(cmd, log, &gemini.Live{
				Client:     client,
				Model:      config.GetString("gemini-live-model"),
				Language:   config.GetString("gemini-live-language"),
				Codes:      config.GetStringMapString("gemini-live-languages"),
				Mode:       mode,
				Vocabulary: config.GetStringSlice("gemini-live-vocabulary"),
				Version:    version,
				Log:        log,
			})
		},
	}
	f := cmd.Flags()
	f.String("gemini-live-model", "gemini-3.5-transcribe-live", "模型")
	f.String("gemini-live-language", "zh-TW", "CLI 沒指定語系時用的語系（BCP-47）")
	f.StringToString("gemini-live-languages", map[string]string{
		"zh-TW": "cmn-Hant-TW", "zh-Hant": "cmn-Hant-TW", "zh-CN": "cmn-Hans-CN", "zh-Hans": "cmn-Hans-CN",
	}, "語系 → Gemini 的語言代碼（cmn-Hant-TW 才會輸出繁體）；設定了就整張取代內建的，沒對到的語系原樣送出")
	f.String("gemini-live-mode", "verbatim", "verbatim（逐字）或 smart（去贅詞、整理格式，但會刪掉重複的話）")
	f.StringSlice("gemini-live-vocabulary", nil, "熱詞清單；設定檔裡寫成 YAML 清單，命令列用逗號分隔（實測會把「火狐」寫成「Firefox」，見 docs/benchmarks.md）")
	return cmd
}

func newDaemonHACmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ha",
		Short: "轉接 Home Assistant 的語音辨識（token 只能放設定檔的 ha-token 或環境變數 RTFS_VOICE_INPUT_HA_TOKEN）",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			log := newLogger()
			c := &ha.Config{
				URL:      config.GetString("ha-url"),
				Token:    config.GetString("ha-token"),
				Entity:   config.GetString("ha-entity"),
				Language: config.GetString("ha-language"),
				VAD:      config.GetBool("ha-vad"),
				Version:  version,
				Client:   &http.Client{},
				Log:      log,
			}
			if err := c.Validate(); err != nil {
				return err
			}
			return serve(cmd, log, c.Handle)
		},
	}
	f := cmd.Flags()
	f.String("ha-url", "", "Home Assistant 的網址，例如 http://homeassistant.local:8123")
	f.String("ha-entity", "", "語音辨識的 entity id，例如 stt.home_assistant_cloud（開發者工具 → 狀態，搜尋 stt.）")
	f.String("ha-language", "zh-TW", "CLI 沒指定語言時使用的語言")
	f.Bool("ha-vad", false, "HA 的引擎會自己判斷講完（例如 HA Cloud 的 STT v2），允許 listen --vad")
	return cmd
}
