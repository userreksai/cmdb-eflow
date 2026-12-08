package flowdsl

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultScheduleTimezone 未配置时区时按北京时间解释表单中的日期时间
	DefaultScheduleTimezone = "Asia/Shanghai"
	// MaxScheduleDelay 延迟执行上限：超出一年的计划通常是填错单位，且过大的值会让时间计算溢出
	MaxScheduleDelay = 365 * 24 * time.Hour

	localDateTimeLayout  = "2006-01-02 15:04:05"
	localMinuteLayout    = "2006-01-02 15:04"
	localDateLayout      = "2006-01-02"
	localTimeLayout      = "15:04:05"
	localShortTimeLayout = "15:04"
)

// Validate 发布时校验执行计划配置（不依赖表单数据的部分）
func (c ScheduleConfig) Validate() error {
	switch c.Type {
	case "", ScheduleImmediate:
		return nil
	case ScheduleDelay:
		if _, err := c.Unit.Duration(); err != nil {
			return err
		}
		switch c.Source.Type {
		case ScheduleSourceFixed:
			_, err := c.DelayDuration(c.Source.Value)
			return err
		case ScheduleSourceTemplateField:
			if strings.TrimSpace(c.Source.Field) == "" {
				return fmt.Errorf("延迟时长来源字段不能为空")
			}
			return nil
		default:
			return fmt.Errorf("不支持的延迟来源: %s", c.Source.Type)
		}
	case ScheduleAt:
		if c.Source.Type != ScheduleSourceTemplateField || strings.TrimSpace(c.Source.Field) == "" {
			return fmt.Errorf("指定时间执行必须选择模板中的日期/时间字段")
		}
		_, err := c.Location()
		return err
	default:
		return fmt.Errorf("不支持的执行时间类型: %s", c.Type)
	}
}

// Duration 单个延迟单位对应的时长
func (u ScheduleUnit) Duration() (time.Duration, error) {
	switch u {
	case ScheduleUnitMinute:
		return time.Minute, nil
	case ScheduleUnitHour:
		return time.Hour, nil
	case ScheduleUnitDay:
		return 24 * time.Hour, nil
	default:
		return 0, fmt.Errorf("不支持的延迟时间单位: %s", u)
	}
}

// DelayDuration 计算延迟时长：必须为正整数且不超过 MaxScheduleDelay（同时避免乘法溢出）
func (c ScheduleConfig) DelayDuration(quantity int64) (time.Duration, error) {
	if quantity <= 0 {
		return 0, fmt.Errorf("延迟时间必须大于 0")
	}
	unit, err := c.Unit.Duration()
	if err != nil {
		return 0, err
	}
	if quantity > int64(MaxScheduleDelay/unit) {
		return 0, fmt.Errorf("延迟时间不能超过 %d 天", int64(MaxScheduleDelay/(24*time.Hour)))
	}
	return time.Duration(quantity) * unit, nil
}

// Location 执行计划使用的时区
func (c ScheduleConfig) Location() (*time.Location, error) {
	name := strings.TrimSpace(c.Timezone)
	if name == "" {
		name = DefaultScheduleTimezone
	}
	location, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("无效的执行时区 %s: %w", name, err)
	}
	return location, nil
}

// SourceLabel 用于错误提示的时间来源字段名
func (c ScheduleConfig) SourceLabel() string {
	if c.Source.TimeField == "" {
		return c.Source.Field
	}
	return c.Source.Field + " + " + c.Source.TimeField
}

// ResolveAt 根据表单数据计算"指定时间执行"的执行时间。
//
// 只填日期（不含时分）时表示"当天执行"：日期是今天则立即执行，是以后的日期则在当天 00:00 执行；
// 其它情况执行时间必须晚于当前时间。
func (c ScheduleConfig) ResolveAt(input map[string]any, now time.Time) (time.Time, error) {
	location, err := c.Location()
	if err != nil {
		return time.Time{}, err
	}
	executeAt, dateOnly, err := resolveScheduledTime(c.Source, input, location)
	if err != nil {
		return time.Time{}, fmt.Errorf("执行时间字段 %s 非法: %w", c.SourceLabel(), err)
	}
	if executeAt.After(now) {
		return executeAt, nil
	}
	if dateOnly && sameDay(executeAt, now.In(location)) {
		return now, nil
	}
	return time.Time{}, fmt.Errorf("执行时间字段 %s 必须晚于当前时间（%s 已过）", c.SourceLabel(),
		executeAt.In(location).Format(localDateTimeLayout))
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.In(a.Location()).Date()
	return ay == by && am == bm && ad == bd
}

func resolveScheduledTime(source ScheduleSource, input map[string]any,
	location *time.Location) (time.Time, bool, error) {
	if source.TimeField == "" {
		return parseScheduledTime(input[source.Field], location)
	}
	date, _, err := parseScheduledTime(input[source.Field], location)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("日期字段 %s %w", source.Field, err)
	}
	clock, err := parseScheduledClock(input[source.TimeField], location)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("时间字段 %s %w", source.TimeField, err)
	}
	date = date.In(location)
	clock = clock.In(location)
	return time.Date(date.Year(), date.Month(), date.Day(), clock.Hour(), clock.Minute(), clock.Second(), 0,
		location), false, nil
}

func parseScheduledClock(value any, location *time.Location) (time.Time, error) {
	switch raw := value.(type) {
	case nil:
		return time.Time{}, fmt.Errorf("不能为空")
	case time.Time:
		return raw.In(location), nil
	case string:
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return time.Time{}, fmt.Errorf("不能为空")
		}
		for _, layout := range []string{localTimeLayout, localShortTimeLayout} {
			if parsed, err := time.ParseInLocation(layout, trimmed, location); err == nil {
				return parsed, nil
			}
		}
		return time.Time{}, fmt.Errorf("格式必须是 HH:mm:ss 或 HH:mm")
	default:
		return time.Time{}, fmt.Errorf("类型必须是时间字符串")
	}
}

// parseScheduledTime 解析日期时间，第二个返回值表示是否只有日期
func parseScheduledTime(value any, location *time.Location) (time.Time, bool, error) {
	switch raw := value.(type) {
	case nil:
		return time.Time{}, false, fmt.Errorf("不能为空")
	case time.Time:
		return raw.In(location), false, nil
	case string:
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return time.Time{}, false, fmt.Errorf("不能为空")
		}
		if parsed, err := time.Parse(time.RFC3339, trimmed); err == nil {
			return parsed.In(location), false, nil
		}
		for _, layout := range []string{localDateTimeLayout, localMinuteLayout} {
			if parsed, err := time.ParseInLocation(layout, trimmed, location); err == nil {
				return parsed, false, nil
			}
		}
		if parsed, err := time.ParseInLocation(localDateLayout, trimmed, location); err == nil {
			return parsed, true, nil
		}
		return time.Time{}, false, fmt.Errorf("无法解析为有效时间格式")
	default:
		return time.Time{}, false, fmt.Errorf("类型必须是时间字符串")
	}
}

// ParseQuantity 解析延迟数量：只接受整数（表单数字组件可能传 float64 或字符串），小数直接拒绝而不是截断
func ParseQuantity(value any) (int64, error) {
	switch raw := value.(type) {
	case nil:
		return 0, fmt.Errorf("不能为空")
	case int:
		return int64(raw), nil
	case int32:
		return int64(raw), nil
	case int64:
		return raw, nil
	case float64:
		if raw != math.Trunc(raw) || math.IsInf(raw, 0) || math.IsNaN(raw) {
			return 0, fmt.Errorf("必须是整数，当前为 %v", raw)
		}
		if raw > math.MaxInt64 || raw < math.MinInt64 {
			return 0, fmt.Errorf("数值超出范围")
		}
		return int64(raw), nil
	case string:
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return 0, fmt.Errorf("不能为空")
		}
		parsed, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("必须是整数: %s", trimmed)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("无法识别的数字类型: %T", value)
	}
}
