package rule

import (
	"testing"

	"github.com/Duke1616/eflow/pkg/flowx/model"
	"github.com/stretchr/testify/assert"
)

func TestCompare_DottedLookup(t *testing.T) {
	testCases := []struct {
		name  string
		vars  model.Variables
		field string
		value any
		want  bool
	}{
		{name: "嵌套对象按点号下钻", vars: model.Variables{"build": map[string]any{"version": "1.2.0"}}, field: "build.version", value: "1.2.0", want: true},
		{name: "多级嵌套", vars: model.Variables{"build": map[string]any{"meta": map[string]any{"env": "prod"}}}, field: "build.meta.env", value: "prod", want: true},
		{name: "JSON 字符串对象可下钻", vars: model.Variables{"form": `{"env":"prod"}`}, field: "form.env", value: "prod", want: true},
		{name: "键名本身带点时优先精确匹配", vars: model.Variables{"a.b": "x", "a": map[string]any{"b": "y"}}, field: "a.b", value: "x", want: true},
		{name: "路径不存在不命中", vars: model.Variables{"build": map[string]any{}}, field: "build.version", value: "1.2.0", want: false},
		{name: "中间值非对象不命中", vars: model.Variables{"build": 1}, field: "build.version", value: "1", want: false},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := Compare{Field: tc.field, Op: model.OpEqual, Value: tc.value}.Eval(tc.vars)
			assert.Equal(t, tc.want, got)
		})
	}
}
