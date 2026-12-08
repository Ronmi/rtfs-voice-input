// Package postprocess 是辨識結果送給 rtfs 之前的後處理：依設定檔裡的順序
// 執行一串步驟，每一步吃字串、吐字串。要新增一種步驟，在 kinds 登記名字與
// 建立函式即可，其他部分不用動。
package postprocess

import (
	"errors"
	"fmt"

	"github.com/go-viper/mapstructure/v2"

	"git.ronmi.tw/ronmi/rtfs-voice-input/internal/lang"
)

// Step 是後處理的一個步驟。失敗時回傳原本的 text 與錯誤。
type Step interface {
	Apply(text string) (string, error)
}

// Spec 是設定檔裡的一個步驟：type 選擇種類，languages 限定只在這些語系執行
// （沒寫就是都執行；"" 代表沒有指定語系），其餘的 key 是該種類的參數。
type Spec struct {
	Type      string         `mapstructure:"type"`
	Languages []string       `mapstructure:"languages"`
	Params    map[string]any `mapstructure:",remain"`
}

// Pipeline 依序執行每個步驟。
type Pipeline []numbered

// numbered 記住步驟在設定檔裡是第幾步，略過其他語系的步驟後錯誤訊息才對得上設定檔。
type numbered struct {
	n int
	Step
}

// Apply 依序套用所有步驟。某一步失敗時沿用它收到的文字，後面的步驟照跑：
// 說出來的話不能因為後處理壞掉而消失。回傳的錯誤是所有失敗的步驟。
func (p Pipeline) Apply(text string) (string, error) {
	var errs []error
	for _, s := range p {
		out, err := s.Apply(text)
		if err != nil {
			errs = append(errs, fmt.Errorf("postprocess 第 %d 步：%w", s.n, err))
			continue
		}
		text = out
	}
	return text, errors.Join(errs...)
}

// kinds 是可用的步驟種類。建立函式只檢查參數、準備輕量的資料；
// 耗時的工作要延後到第一次 Apply，不拖慢開始錄音。
var kinds = map[string]func(params map[string]any) (Step, error){
	"command": newCommand,
	"replace": newReplace,
}

// Build 依設定建立這次辨識用的 Pipeline，只留下適用於 language 的步驟
// （比對規則見 lang.Match；language 為空時只留沒限定語系的，與 languages 含 "" 的）。
// 不認得的種類或參數錯誤會回傳錯誤，不管那一步這次用不用得到。
func Build(specs []Spec, language string) (Pipeline, error) {
	p := make(Pipeline, 0, len(specs))
	for i, sp := range specs {
		newStep, ok := kinds[sp.Type]
		if !ok {
			return nil, fmt.Errorf("postprocess 第 %d 步：不認得的種類 %q", i+1, sp.Type)
		}
		s, err := newStep(sp.Params)
		if err != nil {
			return nil, fmt.Errorf("postprocess 第 %d 步（%s）：%w", i+1, sp.Type, err)
		}
		if len(sp.Languages) > 0 && !lang.Match(sp.Languages, language) {
			continue
		}
		p = append(p, numbered{i + 1, s})
	}
	return p, nil
}

// decodeParams 把步驟的參數解到 out，有不認得的 key 就回傳錯誤（打錯字不會被默默忽略）。
func decodeParams(params map[string]any, out any) error {
	d, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		Result:      out,
		ErrorUnused: true,
	})
	if err != nil {
		return err
	}
	return d.Decode(params)
}
