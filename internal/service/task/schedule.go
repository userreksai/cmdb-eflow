package task

import (
	"fmt"
	"time"

	"github.com/Duke1616/eflow/internal/domain"
	"github.com/Duke1616/eflow/internal/pkg/flowdsl"
)

func (s *taskService) calculateScheduledAt(automation flowdsl.AutoTaskConfig,
	input domain.TaskArgs, ticketTemplateID int64) (int64, error) {
	schedule, err := resolveAutomationSchedule(automation)
	if err != nil {
		return 0, err
	}

	now := time.Now()
	switch schedule.Type {
	case flowdsl.ScheduleImmediate:
		return now.UnixMilli(), nil
	case flowdsl.ScheduleDelay:
		quantity, quantityErr := resolveDelayQuantity(schedule, input, ticketTemplateID)
		if quantityErr != nil {
			return 0, quantityErr
		}
		duration, durationErr := schedule.DelayDuration(quantity)
		if durationErr != nil {
			return 0, durationErr
		}
		return now.Add(duration).UnixMilli(), nil
	case flowdsl.ScheduleAt:
		if err = validateTemplateSource(schedule.Source, ticketTemplateID); err != nil {
			return 0, err
		}
		executeAt, resolveErr := schedule.ResolveAt(input, now)
		if resolveErr != nil {
			return 0, resolveErr
		}
		return executeAt.UnixMilli(), nil
	default:
		return 0, fmt.Errorf("不支持的执行时间类型: %s", schedule.Type)
	}
}

// resolveAutomationSchedule 提取自动化执行调度规格（若未显式配置则为立即执行）
func resolveAutomationSchedule(automation flowdsl.AutoTaskConfig) (flowdsl.ScheduleConfig, error) {
	if automation.Schedule != nil {
		return *automation.Schedule, nil
	}
	return flowdsl.ScheduleConfig{Type: flowdsl.ScheduleImmediate}, nil
}

func resolveDelayQuantity(schedule flowdsl.ScheduleConfig, input domain.TaskArgs,
	ticketTemplateID int64) (int64, error) {
	switch schedule.Source.Type {
	case flowdsl.ScheduleSourceFixed:
		return schedule.Source.Value, nil
	case flowdsl.ScheduleSourceTemplateField:
		if err := validateTemplateSource(schedule.Source, ticketTemplateID); err != nil {
			return 0, err
		}
		parsed, err := flowdsl.ParseQuantity(input[schedule.Source.Field])
		if err != nil {
			return 0, fmt.Errorf("延迟字段 %s 非法: %w", schedule.Source.Field, err)
		}
		return parsed, nil
	default:
		return 0, fmt.Errorf("不支持的延迟来源: %s", schedule.Source.Type)
	}
}

func validateTemplateSource(source flowdsl.ScheduleSource, ticketTemplateID int64) error {
	if source.Type != flowdsl.ScheduleSourceTemplateField {
		return fmt.Errorf("指定时间必须来自模板字段")
	}
	if source.Field == "" {
		return fmt.Errorf("模板字段配置缺少字段")
	}
	if source.TemplateID > 0 && ticketTemplateID != source.TemplateID {
		return fmt.Errorf("当前工单模板与执行时间字段所属模板不一致")
	}
	return nil
}
