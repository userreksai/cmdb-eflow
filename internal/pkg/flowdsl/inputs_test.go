package flowdsl

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAutoTaskConfigSelectInputs(t *testing.T) {
	input := map[string]any{
		"env": "prod", "app": "web", "secret_note": "x",
		"ticket_id": int64(1), "process_inst_id": "p1", "user_info": "{}",
		"build": map[string]any{"version": "1.0"},
	}
	testCases := []struct {
		name   string
		fields []string
		want   map[string]any
	}{
		{name: "未配置白名单时全部传入", fields: nil, want: input},
		{
			name:   "只传白名单字段与系统变量",
			fields: []string{"env", " build "},
			want: map[string]any{
				"env": "prod", "build": map[string]any{"version": "1.0"},
				"ticket_id": int64(1), "process_inst_id": "p1", "user_info": "{}",
			},
		},
		{
			name:   "白名单字段不存在时不补出",
			fields: []string{"missing"},
			want:   map[string]any{"ticket_id": int64(1), "process_inst_id": "p1", "user_info": "{}"},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := AutoTaskConfig{InputFields: tc.fields}
			assert.Equal(t, tc.want, cfg.SelectInputs(input))
		})
	}
}

func TestAutoTaskConfigValidateInputFields(t *testing.T) {
	tooMany := make([]string, MaxInputFields+1)
	for i := range tooMany {
		tooMany[i] = string(rune('a'+i%26)) + string(rune('a'+i/26))
	}
	testCases := []struct {
		name    string
		fields  []string
		wantErr bool
	}{
		{name: "未配置", fields: nil},
		{name: "正常", fields: []string{"env", "app"}},
		{name: "空字段名", fields: []string{"env", " "}, wantErr: true},
		{name: "重复字段", fields: []string{"env", " env"}, wantErr: true},
		{name: "超过上限", fields: tooMany, wantErr: true},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := AutoTaskConfig{InputFields: tc.fields}.ValidateInputFields()
			assert.Equal(t, tc.wantErr, err != nil)
		})
	}
}
