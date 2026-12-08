package postprocess

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// command 把文字從 stdin 送給外部指令，用它的 stdout 當結果。
// 例如繁中使用者用 opencc 簡轉繁：command: [opencc, -c, s2tw.json]。
// 理由見 INTENT.md「後處理」：只對部分使用者有用的處理交給外部指令，不編進執行檔。
type command struct {
	argv    []string
	timeout time.Duration
}

// newCommand 的參數：
//
//	command: [opencc, -c, s2tw.json]   # argv，不經過 shell
//	timeout: 2s                        # 選填
func newCommand(params map[string]any) (Step, error) {
	var cfg struct {
		Command []string `mapstructure:"command"`
		Timeout string   `mapstructure:"timeout"`
	}
	if err := decodeParams(params, &cfg); err != nil {
		return nil, err
	}
	if len(cfg.Command) == 0 || cfg.Command[0] == "" {
		return nil, errors.New("缺少 command（要執行的指令與參數，寫成清單）")
	}
	s := command{argv: cfg.Command, timeout: 2 * time.Second}
	if cfg.Timeout != "" {
		d, err := time.ParseDuration(cfg.Timeout)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("timeout 格式錯誤：%q（例如 2s、500ms）", cfg.Timeout)
		}
		s.timeout = d
	}
	return s, nil
}

func (s command) Apply(text string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, s.argv[0], s.argv[1:]...) //nolint:gosec // 執行使用者在設定檔指定的指令正是這個步驟的用途
	// 補上換行：逐行處理的工具（例如 opencc）讀不到行尾可能會少輸出最後一行。
	cmd.Stdin = strings.NewReader(text + "\n")
	// 指令自己開的子程序若還握著 stdout，逾時砍掉指令後也不要一直等。
	cmd.WaitDelay = 500 * time.Millisecond
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return text, fmt.Errorf("%s 超過 %s 沒有結束", s.argv[0], s.timeout)
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
			msg = msg[i+1:]
		}
		if msg != "" {
			return text, fmt.Errorf("%s 失敗：%w（%s）", s.argv[0], err, msg)
		}
		return text, fmt.Errorf("%s 失敗：%w", s.argv[0], err)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}
