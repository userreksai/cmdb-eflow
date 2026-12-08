package flowdsl

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestScheduleConfigResolveAt(t *testing.T) {
	location, err := time.LoadLocation(DefaultScheduleTimezone)
	require.NoError(t, err)
	now := time.Date(2026, 12, 8, 15, 0, 0, 0, location)
	cfg := ScheduleConfig{Type: ScheduleAt, Source: ScheduleSource{Type: ScheduleSourceTemplateField, Field: "at"}}

	testCases := []struct {
		name    string
		value   any
		want    time.Time
		wantErr string
	}{
		{name: "只填今天的日期立即执行", value: "2026-12-08", want: now},
		{name: "只填以后的日期在当天零点执行", value: "2026-12-10", want: time.Date(2026, 12, 10, 0, 0, 0, 0, location)},
		{name: "过去的日期拒绝", value: "2026-12-07", wantErr: "必须晚于当前时间"},
		{name: "今天已过的时间点拒绝", value: "2026-12-08 09:00:00", wantErr: "必须晚于当前时间"},
		{name: "精确到分钟的时间", value: "2026-12-08 18:30", want: time.Date(2026, 12, 8, 18, 30, 0, 0, location)},
		{name: "格式非法", value: "明天", wantErr: "无法解析"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := cfg.ResolveAt(map[string]any{"at": tc.value}, now)
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.True(t, tc.want.Equal(got), "want %s got %s", tc.want, got)
		})
	}
}

func TestScheduleConfigDelayAndQuantity(t *testing.T) {
	day := ScheduleConfig{Type: ScheduleDelay, Unit: ScheduleUnitDay}
	minute := ScheduleConfig{Type: ScheduleDelay, Unit: ScheduleUnitMinute}
	testCases := []struct {
		name    string
		cfg     ScheduleConfig
		value   any
		want    time.Duration
		wantErr string
	}{
		{name: "整数天", cfg: day, value: float64(2), want: 48 * time.Hour},
		{name: "字符串整数", cfg: minute, value: "30", want: 30 * time.Minute},
		{name: "小数拒绝而不是截断", cfg: day, value: 1.5, wantErr: "必须是整数"},
		{name: "超过一年拒绝", cfg: day, value: int64(366), wantErr: "不能超过 365 天"},
		{name: "超大数值不溢出", cfg: day, value: "106752", wantErr: "不能超过 365 天"},
		{name: "零拒绝", cfg: minute, value: 0, wantErr: "必须大于 0"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			quantity, err := ParseQuantity(tc.value)
			if err == nil {
				var duration time.Duration
				duration, err = tc.cfg.DelayDuration(quantity)
				if err == nil {
					assert.Equal(t, tc.want, duration)
				}
			}
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestScheduleConfigValidate(t *testing.T) {
	testCases := []struct {
		name    string
		cfg     ScheduleConfig
		wantErr bool
	}{
		{name: "立即执行", cfg: ScheduleConfig{Type: ScheduleImmediate}},
		{name: "固定延迟", cfg: ScheduleConfig{Type: ScheduleDelay, Unit: ScheduleUnitHour,
			Source: ScheduleSource{Type: ScheduleSourceFixed, Value: 2}}},
		{name: "固定延迟超限", cfg: ScheduleConfig{Type: ScheduleDelay, Unit: ScheduleUnitDay,
			Source: ScheduleSource{Type: ScheduleSourceFixed, Value: 400}}, wantErr: true},
		{name: "延迟缺单位", cfg: ScheduleConfig{Type: ScheduleDelay,
			Source: ScheduleSource{Type: ScheduleSourceFixed, Value: 2}}, wantErr: true},
		{name: "指定时间缺字段", cfg: ScheduleConfig{Type: ScheduleAt,
			Source: ScheduleSource{Type: ScheduleSourceTemplateField}}, wantErr: true},
		{name: "时区非法", cfg: ScheduleConfig{Type: ScheduleAt, Timezone: "Mars/Base",
			Source: ScheduleSource{Type: ScheduleSourceTemplateField, Field: "at"}}, wantErr: true},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.wantErr, tc.cfg.Validate() != nil)
		})
	}
}
