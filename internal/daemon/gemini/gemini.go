// Package gemini 是轉接 Google Gemini API 的 daemon，有兩種：
//   - Unary：一般 API（generateContent），收完整段音訊才送出，可以用自由的 prompt。
//   - Live：專用的串流語音辨識（transcribe-live），邊收邊送，放開按鍵後很快有結果。
package gemini

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"google.golang.org/genai"

	"git.ronmi.tw/ronmi/rtfs-voice-input/internal/daemon"
	"git.ronmi.tw/ronmi/rtfs-voice-input/wyoming"
)

var attribution = wyoming.Attribution{Name: "Google Gemini", URL: "https://ai.google.dev/"}

// NewClient 建立 Gemini API 的 client。Live API 只在 v1beta，一般 API 也用同一個版本。
// baseURL 為空時用官方的位址（測試時指向假的 server）。
func NewClient(ctx context.Context, apiKey, baseURL string) (*genai.Client, error) {
	if apiKey == "" {
		return nil, errors.New("缺少設定：gemini-api-key（只能放設定檔或環境變數 RTFS_VOICE_INPUT_GEMINI_API_KEY）")
	}
	return genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:      apiKey,
		Backend:     genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{APIVersion: "v1beta", BaseURL: baseURL},
	})
}

// describeError 把 Gemini 的錯誤轉成給人看的一行字（CLI 會直接顯示在 OSD）。
func describeError(err error) error {
	if apiErr, ok := errors.AsType[genai.APIError](err); ok {
		if apiErr.Code == http.StatusTooManyRequests {
			return fmt.Errorf("請求次數或額度已達 Gemini 的上限（429）：%s", apiErr.Message)
		}
		return fmt.Errorf("呼叫 Gemini 失敗（%d %s）：%s", apiErr.Code, apiErr.Status, apiErr.Message)
	}
	return fmt.Errorf("呼叫 Gemini 失敗：%w", err)
}

// hotwords 合併請求帶來的熱詞與設定的熱詞，去掉重複，names 優先。
func hotwords(req daemon.Request, base []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, list := range [][]string{req.Names, req.Terms, base} {
		for _, w := range list {
			w = strings.TrimSpace(w)
			if w != "" && !seen[w] {
				seen[w] = true
				out = append(out, w)
			}
		}
	}
	return out
}
