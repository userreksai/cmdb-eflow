package task

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Duke1616/eflow/internal/domain"
	"github.com/Duke1616/eflow/internal/errs"
	"github.com/gotomicro/ego/core/elog"
)

// AttentionNotifier 自动化节点停在需要人工处理的状态时通知责任人（尽力而为，不返回错误）
type AttentionNotifier interface {
	NotifyTaskAttention(ctx context.Context, task domain.Task, reason string)
}

type noopNotifier struct{}

func (noopNotifier) NotifyTaskAttention(context.Context, domain.Task, string) {}

var ErrInvalidSkipReason = errs.BadRequest("INVALID_SKIP_REASON", "跳过原因不能为空且不能超过 500 个字符")

const (
	reasonRetryExhausted   = "执行失败且自动重试已用尽，等待人工重试或跳过"
	reasonContinueOnFailed = "执行失败且自动重试已用尽，按失败策略忽略失败继续流转"
)

// failurePolicy 节点失败处理策略（来自流程设计器的自动化节点配置）
type failurePolicy struct {
	retryMax          int
	continueOnFailure bool
}

// HandleFailedTask 按节点的失败策略处理失败任务：
//   - 尝试次数未超过 1 + retry_max：自动重试（与 GitHub Actions / Jenkins retry 语义一致）；
//   - 重试用尽且 on_failure=continue：跳过本节点，outcome=failure 写入流程变量，由网关决定后续走向；
//   - 否则转阻塞并通知发起人，等待人工重试或跳过。
func (s *taskService) HandleFailedTask(ctx context.Context, id int64) error {
	task, err := s.tasks.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if task.Status != domain.TaskStatusFailed {
		return nil
	}
	ctx = tenantContext(ctx, task.TenantID)
	attempts, err := s.attempts.ListByTaskID(ctx, id)
	if err != nil {
		return err
	}
	policy, err := s.resolveFailurePolicy(ctx, task)
	if err != nil {
		return s.blockAndNotify(ctx, task, fmt.Sprintf("读取节点失败策略失败: %v", err))
	}
	if len(attempts) < 1+policy.retryMax {
		return s.retry(ctx, id, true)
	}
	if policy.continueOnFailure {
		if err = s.tasks.Skip(ctx, id, domain.TaskOutcomeFailure, reasonContinueOnFailed); err != nil {
			return err
		}
		s.notifyAttention(ctx, task, reasonContinueOnFailed+lastErrorSuffix(task))
		return nil
	}
	return s.blockAndNotify(ctx, task, reasonRetryExhausted+lastErrorSuffix(task))
}

// resolveFailurePolicy 补偿任务不走流程推进，沿用固定的有限次自动重试
func (s *taskService) resolveFailurePolicy(ctx context.Context, task domain.Task) (failurePolicy, error) {
	if task.ExecutionKind == domain.TaskExecutionCompensation {
		return failurePolicy{retryMax: maxTaskAttempts - 1}, nil
	}
	t, err := s.tickets.GetByID(ctx, task.TicketID)
	if err != nil {
		return failurePolicy{}, err
	}
	graph, err := s.loadGraph(ctx, task, t)
	if err != nil {
		return failurePolicy{}, err
	}
	cfg, err := automationConfig(graph, task.NodeID)
	if err != nil {
		return failurePolicy{}, err
	}
	return failurePolicy{retryMax: cfg.RetryMax, continueOnFailure: cfg.ContinueOnFailure()}, nil
}

// SkipTask 人工跳过失败/阻塞/已取消的流程自动化任务，流程按 outcome=skipped 继续流转
func (s *taskService) SkipTask(ctx context.Context, id int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" || len([]rune(reason)) > 500 {
		return ErrInvalidSkipReason
	}
	task, err := s.tasks.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if err = task.CanSkip(); err != nil {
		return err
	}
	ctx = tenantContext(ctx, task.TenantID)
	if task.Status == domain.TaskStatusCancelled {
		// 已取消任务跳过前同样确认旧执行已终止，避免跳过后脚本仍在后台产生副作用
		if err = s.confirmCancelledAttemptTerminated(ctx, task); err != nil {
			return err
		}
	}
	return s.tasks.Skip(ctx, id, domain.TaskOutcomeSkipped, "人工跳过: "+reason)
}

func (s *taskService) blockAndNotify(ctx context.Context, task domain.Task, reason string) error {
	if err := s.tasks.Block(ctx, task.ID, reason); err != nil {
		return err
	}
	s.notifyAttention(ctx, task, reason)
	return nil
}

// BlockUnadvanced 已完成但无法推进流程（如网关无匹配分支）的任务转为阻塞并通知发起人
func (s *taskService) BlockUnadvanced(ctx context.Context, id int64, reason string) error {
	if err := s.tasks.BlockUnadvanced(ctx, id, reason); err != nil {
		return err
	}
	if task, err := s.tasks.FindByID(ctx, id); err == nil {
		s.notifyAttention(ctx, task, reason)
	} else {
		s.logger.Warn("查询阻塞任务失败，跳过通知", elog.Int64("taskID", id), elog.FieldErr(err))
	}
	return nil
}

func (s *taskService) blockTask(ctx context.Context, taskID int64, cause error) error {
	err := s.tasks.Block(ctx, taskID, cause.Error())
	if err != nil {
		return errors.Join(cause, fmt.Errorf("更新自动化任务阻塞状态失败: %w", err))
	}
	if task, findErr := s.tasks.FindByID(ctx, taskID); findErr == nil && task.Status == domain.TaskStatusBlocked {
		s.notifyAttention(ctx, task, cause.Error())
	}
	return cause
}

func lastErrorSuffix(task domain.Task) string {
	if msg := strings.TrimSpace(task.LastError); msg != "" {
		return "（最近错误: " + msg + "）"
	}
	return ""
}

func (s *taskService) notifyAttention(ctx context.Context, task domain.Task, reason string) {
	if s.notifier != nil {
		s.notifier.NotifyTaskAttention(ctx, task, reason)
	}
}
