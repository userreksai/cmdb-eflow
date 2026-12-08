package ticket

import (
	"testing"
	"time"

	"github.com/Duke1616/eflow/internal/pkg/flowdsl"
	"github.com/stretchr/testify/require"
)

func TestCheckAutomationSchedules(t *testing.T) {
	location, err := time.LoadLocation(flowdsl.DefaultScheduleTimezone)
	require.NoError(t, err)
	now := time.Date(2026, 12, 8, 15, 0, 0, 0, location)
	atNode := map[string]any{"id": "deploy", "type": "automation", "properties": map[string]any{
		"name": "发布", "codebook_id": 1, "runner_id": 2,
		"schedule": map[string]any{"type": "at", "source": map[string]any{
			"type": "template_field", "field": "release_at", "template_id": 10,
		}},
	}}
	delayNode := map[string]any{"id": "verify", "type": "automation", "properties": map[string]any{
		"name": "验证", "codebook_id": 1, "runner_id": 2,
		"schedule": map[string]any{"type": "delay", "unit": "day", "source": map[string]any{
			"type": "template_field", "field": "delay_days",
		}},
	}}
	graph, err := flowdsl.Parse(map[string]any{"nodes": []any{atNode, delayNode}, "edges": []any{}})
	require.NoError(t, err)

	testCases := []struct {
		name       string
		templateID int64
		data       map[string]any
		wantErr    string
	}{
		{name: "未来时间通过", templateID: 10, data: map[string]any{"release_at": "2026-12-09 20:00:00"}},
		{name: "只填今天日期通过", templateID: 10, data: map[string]any{"release_at": "2026-12-08"}},
		{name: "已过的发布时间提单即拒绝", templateID: 10, data: map[string]any{"release_at": "2026-12-08 09:00:00"},
			wantErr: "必须晚于当前时间"},
		{name: "其它模板的字段不校验", templateID: 11, data: map[string]any{"release_at": "2020-01-01"}},
		{name: "提单未填写的字段不校验", templateID: 10, data: map[string]any{}},
		{name: "延迟天数为小数拒绝", templateID: 10, data: map[string]any{"delay_days": 1.5}, wantErr: "必须是整数"},
		{name: "延迟天数超过一年拒绝", templateID: 10, data: map[string]any{"delay_days": float64(500)}, wantErr: "365 天"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkAutomationSchedules(graph, tc.templateID, tc.data, now)
			if tc.wantErr != "" {
				require.ErrorIs(t, err, ValidationError)
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}
