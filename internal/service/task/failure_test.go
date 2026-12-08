package task

import (
	"context"
	"testing"

	"github.com/Duke1616/eflow/internal/domain"
	"github.com/Duke1616/eflow/internal/repository"
	workflowSvc "github.com/Duke1616/eflow/internal/service/workflow"
	"github.com/stretchr/testify/require"
)

func TestHandleFailedTaskPolicy(t *testing.T) {
	testCases := []struct {
		name         string
		props        map[string]any
		kind         domain.TaskExecutionKind
		status       domain.TaskStatus
		attempts     int
		wantRetry    bool
		wantSkip     string
		wantBlock    bool
		wantNotified bool
	}{
		{name: "默认不自动重试：失败即阻塞并通知", attempts: 1, wantBlock: true, wantNotified: true},
		{name: "未超过重试次数时自动重试", props: map[string]any{"retry_max": 2}, attempts: 2, wantRetry: true},
		{name: "重试用尽后阻塞并通知", props: map[string]any{"retry_max": 2}, attempts: 3, wantBlock: true, wantNotified: true},
		{
			name: "失败策略为继续时以 failure 结果跳过", props: map[string]any{"on_failure": "continue"},
			attempts: 1, wantSkip: domain.TaskOutcomeFailure, wantNotified: true,
		},
		{name: "补偿任务固定有限次重试", kind: domain.TaskExecutionCompensation, attempts: 1, wantRetry: true},
		{name: "非失败状态不处理", status: domain.TaskStatusCancelled, attempts: 1},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			props := map[string]any{"name": "部署", "codebook_id": 1, "runner_id": 2}
			for k, v := range tc.props {
				props[k] = v
			}
			status := tc.status
			if status == 0 {
				status = domain.TaskStatusFailed
			}
			kind := tc.kind
			if kind == "" {
				kind = domain.TaskExecutionProcess
			}
			task := domain.Task{ID: 1, TicketID: 7, NodeID: "deploy", Status: status, ExecutionKind: kind}
			tasks := &failureTaskRepoStub{task: task}
			attempts := &failureAttemptRepoStub{count: tc.attempts}
			notifier := &notifierStub{}
			svc := &taskService{
				tasks: tasks, attempts: attempts, notifier: notifier,
				tickets: &ticketServiceStub{ticket: domain.Ticket{Id: 7, WorkflowId: 3}},
				workflows: &failureWorkflowStub{flow: map[string]any{"nodes": []map[string]any{
					{"id": "deploy", "type": "automation", "properties": props},
				}}},
			}

			err := svc.HandleFailedTask(context.Background(), task.ID)

			require.NoError(t, err)
			require.Equal(t, tc.wantRetry, tasks.prepareRetry > 0)
			require.Equal(t, tc.wantSkip, tasks.skipOutcome)
			require.Equal(t, tc.wantBlock, tasks.blockReason != "")
			require.Equal(t, tc.wantNotified, notifier.calls > 0)
		})
	}
}

func TestSkipTask(t *testing.T) {
	testCases := []struct {
		name    string
		status  domain.TaskStatus
		kind    domain.TaskExecutionKind
		reason  string
		wantErr string
	}{
		{name: "阻塞任务人工跳过", status: domain.TaskStatusBlocked, kind: domain.TaskExecutionProcess, reason: "已人工发布"},
		{name: "原因必填", status: domain.TaskStatusBlocked, kind: domain.TaskExecutionProcess, reason: " ", wantErr: "跳过原因"},
		{name: "运行中任务不能跳过", status: domain.TaskStatusRunning, kind: domain.TaskExecutionProcess, reason: "x", wantErr: "可以跳过"},
		{name: "补偿任务不能跳过", status: domain.TaskStatusFailed, kind: domain.TaskExecutionCompensation, reason: "x", wantErr: "补偿"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tasks := &failureTaskRepoStub{task: domain.Task{ID: 1, Status: tc.status, ExecutionKind: tc.kind}}
			svc := &taskService{tasks: tasks}

			err := svc.SkipTask(context.Background(), 1, tc.reason)

			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				require.Empty(t, tasks.skipOutcome)
				return
			}
			require.NoError(t, err)
			require.Equal(t, domain.TaskOutcomeSkipped, tasks.skipOutcome)
		})
	}
}

type failureTaskRepoStub struct {
	repository.TaskRepository
	task         domain.Task
	prepareRetry int
	skipOutcome  string
	blockReason  string
	cancelled    int
}

func (s *failureTaskRepoStub) FindByID(context.Context, int64) (domain.Task, error) {
	return s.task, nil
}

func (s *failureTaskRepoStub) PrepareRetry(context.Context, int64) error {
	s.prepareRetry++
	// 重试后进入等待状态，StartTask 读取到非等待任务时直接返回，避免触发真实提交
	s.task.Status = domain.TaskStatusRunning
	return nil
}

func (s *failureTaskRepoStub) Skip(_ context.Context, _ int64, outcome, _ string) error {
	s.skipOutcome = outcome
	return nil
}

func (s *failureTaskRepoStub) Block(_ context.Context, _ int64, reason string) error {
	s.blockReason = reason
	return nil
}

type failureAttemptRepoStub struct {
	repository.TaskAttemptRepository
	count int
}

func (s *failureAttemptRepoStub) ListByTaskID(context.Context, int64) ([]domain.TaskAttempt, error) {
	return make([]domain.TaskAttempt, s.count), nil
}

type failureWorkflowStub struct {
	workflowSvc.Service
	flow map[string]any
}

func (s *failureWorkflowStub) FindInstanceFlow(context.Context, int64, int, int,
	...domain.EngineType) (domain.Workflow, error) {
	return domain.Workflow{FlowData: s.flow}, nil
}

type notifierStub struct{ calls int }

func (s *notifierStub) NotifyTaskAttention(context.Context, domain.Task, string) { s.calls++ }

func (s *failureTaskRepoStub) CancelUnstartedByInstance(context.Context, domain.ID, string) (int64, error) {
	s.cancelled++
	return 1, nil
}

func TestStartTaskCancelsTaskOfClosedTicket(t *testing.T) {
	testCases := []struct {
		name          string
		ticketStatus  domain.Status
		kind          domain.TaskExecutionKind
		wantCancelled bool
	}{
		{name: "工单已办结时取消残留任务", ticketStatus: domain.END, kind: domain.TaskExecutionProcess, wantCancelled: true},
		{name: "工单已撤回时取消残留任务", ticketStatus: domain.WITHDRAW, kind: domain.TaskExecutionProcess, wantCancelled: true},
		{name: "补偿任务不受影响", ticketStatus: domain.WITHDRAW, kind: domain.TaskExecutionCompensation},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tasks := &failureTaskRepoStub{task: domain.Task{
				ID: 1, TicketID: 7, Status: domain.TaskStatusWaiting, ExecutionKind: tc.kind,
			}}
			svc := &taskService{
				tasks: tasks, tickets: &ticketServiceStub{ticket: domain.Ticket{Id: 7, Status: tc.ticketStatus}},
			}

			closed, err := svc.cancelIfProcessClosed(context.Background(), tasks.task)

			require.NoError(t, err)
			require.Equal(t, tc.wantCancelled, closed)
			require.Equal(t, tc.wantCancelled, tasks.cancelled > 0)
		})
	}
}
