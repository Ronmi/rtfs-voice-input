package postprocess

import (
	"errors"
	"strings"
)

// replace 是自訂替換表：專有名詞、app 名稱，以及不吃熱詞的後端常見的錯字。
type replace struct {
	r *strings.Replacer
}

// newReplace 的參數：
//
//	pairs:
//	  - {from: 火爐, to: 火狐}
//
// 用清單而不是 map：同一個位置有好幾條對得上時，寫在前面的優先，順序要保留；
// 而且 viper 會把 map 的 key 轉成小寫。
func newReplace(params map[string]any) (Step, error) {
	var cfg struct {
		Pairs []struct {
			From string `mapstructure:"from"`
			To   string `mapstructure:"to"`
		} `mapstructure:"pairs"`
	}
	if err := decodeParams(params, &cfg); err != nil {
		return nil, err
	}
	args := make([]string, 0, 2*len(cfg.Pairs))
	for _, p := range cfg.Pairs {
		if p.From == "" {
			return nil, errors.New("pairs 裡有空的 from")
		}
		args = append(args, p.From, p.To)
	}
	return replace{strings.NewReplacer(args...)}, nil
}

func (s replace) Apply(text string) (string, error) {
	return s.r.Replace(text), nil
}
