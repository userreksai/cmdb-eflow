package ticket

import (
	"context"
	"fmt"
	"time"

	"github.com/Duke1616/eflow/internal/domain"
	"github.com/Duke1616/eflow/internal/pkg/flowdsl"
)

// validateAutomationSchedules 提单时提前校验自动化节点引用的执行时间/延迟字段，
// 避免审批走完才发现发布窗口已过或填错，任务在运行时才被阻塞。
// 字段在提单时未填写（如后续审批节点再补录）的不在此处校验。
func (s *ticketService) validateAutomationSchedules(ctx context.Context, req domain.Ticket) error {
	if s.workflowSvc == nil {
		return nil
	}
	wf, err := s.workflowSvc.Find(ctx, req.WorkflowId)
	if err != nil {
		return fmt.Errorf("查询工单流程失败: %w", err)
	}
	graph, err := flowdsl.Parse(wf.FlowData)
	if err != nil {
		return fmt.Errorf("解析工单流程失败: %w", err)
	}
	return checkAutomationSchedules(graph, req.TemplateId, req.Data, time.Now())
}

func checkAutomationSchedules(graph flowdsl.IGraph, templateID int64, data map[string]any, now time.Time) error {
	for _, node := range graph.GetOrderedNodes() {
		cfg, ok := node.AsAutoTask()
		if !ok || cfg == nil || cfg.Schedule == nil {
			continue
		}
		schedule := *cfg.Schedule
		source := schedule.Source
		if source.Type != flowdsl.ScheduleSourceTemplateField || source.Field == "" ||
			(source.TemplateID > 0 && source.TemplateID != templateID) {
			continue
		}
		if _, filled := data[source.Field]; !filled {
			continue
		}
		if err := checkSchedule(schedule, data, now); err != nil {
			return fmt.Errorf("%w: 自动化节点「%s」%v", ValidationError, node.Name, err)
		}
	}
	return nil
}

func checkSchedule(schedule flowdsl.ScheduleConfig, data map[string]any, now time.Time) error {
	switch schedule.Type {
	case flowdsl.ScheduleAt:
		if schedule.Source.TimeField != "" {
			if _, filled := data[schedule.Source.TimeField]; !filled {
				return nil
			}
		}
		_, err := schedule.ResolveAt(data, now)
		return err
	case flowdsl.ScheduleDelay:
		quantity, err := flowdsl.ParseQuantity(data[schedule.Source.Field])
		if err != nil {
			return fmt.Errorf("延迟字段 %s 非法: %w", schedule.Source.Field, err)
		}
		_, err = schedule.DelayDuration(quantity)
		return err
	default:
		return nil
	}
}
