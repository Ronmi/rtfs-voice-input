// Package lang 比對 BCP-47 語言代碼，CLI 與各 daemon 共用同一套規則
// （RFC 4647 的 lookup）：先找完整代碼，再從結尾一段一段去掉
// （zh-Hant-TW → zh-Hant → zh），不分大小寫。
// 設定檔的 map 經過 viper 後 key 會變成小寫，所以一定要不分大小寫。
package lang

import (
	"slices"
	"strings"
)

// Lookup 依上述規則在 m 裡找 tag 對應的值；tag 為空或找不到時 ok 為 false。
func Lookup[V any](m map[string]V, tag string) (v V, ok bool) {
	if tag == "" || len(m) == 0 {
		return v, false
	}
	lower := make(map[string]V, len(m))
	for k, val := range m {
		lower[strings.ToLower(k)] = val
	}
	t := strings.ToLower(tag)
	for {
		if v, ok = lower[t]; ok {
			return v, true
		}
		i := strings.LastIndexByte(t, '-')
		if i < 0 {
			return v, false
		}
		t = t[:i]
	}
}

// Match 回報 tag 是否落在 ranges 之內（同 Lookup 的規則，例如 zh 涵蓋 zh-TW）。
// ranges 裡的空字串代表「沒有指定語系」，只對上空的 tag。
func Match(ranges []string, tag string) bool {
	if tag == "" {
		return slices.Contains(ranges, "")
	}
	m := make(map[string]struct{}, len(ranges))
	for _, r := range ranges {
		m[r] = struct{}{}
	}
	_, ok := Lookup(m, tag)
	return ok
}
