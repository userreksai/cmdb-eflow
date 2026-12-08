package task

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestParseOutput(t *testing.T) {
	testCases := []struct {
		name string
		raw  string
		want map[string]any
	}{
		{name: "空输出", raw: "  ", want: map[string]any{}},
		{name: "JSON 对象原样作为输出", raw: `{"version":"1.2.0","ok":true}`, want: map[string]any{"version": "1.2.0", "ok": true}},
		{name: "非对象结果放在 raw 字段", raw: "done", want: map[string]any{"raw": "done"}},
		{name: "JSON 数组同样放在 raw 字段", raw: `[1,2]`, want: map[string]any{"raw": "[1,2]"}},
		{name: "超出上限只保留截断标记", raw: `"` + strings.Repeat("x", maxOutputBytes) + `"`, want: map[string]any{"truncated": true}},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, parseOutput(tc.raw))
		})
	}
}
