// rtfs-voice-input 是 rtfs 的語音輸入：錄音後交給 Wyoming 語音辨識服務，
// 介面見 docs/rtfs-interface.md。CLI 與 Go 寫的 daemon 都是這支程式的子指令。
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

const (
	appName    = "rtfs-voice-input"
	defaultURI = "tcp://127.0.0.1:10300"
)

// version 在打包時用 -ldflags "-X main.version=..." 設定。
var version = "dev"

func main() {
	// rtfs 結束時可能直接送 SIGTERM；視同 cancel，並確保 pw-record 跟著結束。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := newRootCmd().ExecuteContext(ctx)
	stop()
	if err != nil && !errors.Is(err, errCanceled) {
		// stderr 會被 rtfs 用 OSD 顯示，所以是給人看的一行字，不是結構化 log。
		fmt.Fprintln(os.Stderr, appName+":", err)
		os.Exit(1)
	}
}

// config 是設定值的來源，優先順序：命令列參數 > 環境變數 > 設定檔 > 預設值。
// 每個 key 對應同名的參數，環境變數則是 RTFS_VOICE_INPUT_ 加上大寫、- 換成 _。
var config = viper.New()

func newRootCmd() *cobra.Command {
	var cfgFile string
	root := &cobra.Command{
		Use:           appName,
		Short:         "rtfs 的語音輸入：錄音並交給語音辨識服務",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			return loadConfig(cmd, cfgFile)
		},
	}
	root.PersistentFlags().StringVar(&cfgFile, "config", "", "設定檔（預設 $XDG_CONFIG_HOME/rtfs-voice-input/config.yaml，不存在就略過）")
	root.PersistentFlags().String("uri", defaultURI, "語音辨識服務的位址（tcp://主機:埠）")
	root.AddCommand(newListenCmd(), newTranscribeCmd(), newStatusCmd(), newDaemonCmd())
	return root
}

// loadConfig 讀設定檔與環境變數，並綁定這次執行的子指令的參數。
func loadConfig(cmd *cobra.Command, cfgFile string) error {
	config.SetEnvPrefix(strings.ReplaceAll(appName, "-", "_"))
	config.SetEnvKeyReplacer(strings.NewReplacer("-", "_", ".", "_"))
	config.AutomaticEnv()
	if err := config.BindPFlags(cmd.Flags()); err != nil {
		return err
	}

	if cfgFile != "" {
		config.SetConfigFile(cfgFile)
		if err := config.ReadInConfig(); err != nil {
			return fmt.Errorf("讀取設定檔失敗：%w", err)
		}
		return nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil //nolint:nilerr // 沒有家目錄設定就只是沒有預設設定檔
	}
	config.SetConfigFile(filepath.Join(dir, appName, "config.yaml"))
	if err := config.ReadInConfig(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("讀取設定檔失敗：%w", err)
	}
	return nil
}

func warnf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, appName+": "+format+"\n", args...)
}
