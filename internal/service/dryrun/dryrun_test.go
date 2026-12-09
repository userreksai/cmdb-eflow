package dryrun

import (
	"context"
	"strings"
	"testing"

	etaskclient "github.com/Duke1616/eflow/internal/client/etask"
	"github.com/Duke1616/eflow/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeEtask 记录提交的执行尝试，返回固定的执行单元与执行状态
type fakeEtask struct {
	runner     etaskclient.Runner
	dispatched []domain.TaskAttempt
	status     string
}

func (f *fakeEtask) FindByID(context.Context, int64) (etaskclient.Runner, error) { return f.runner, nil }
func (f *fakeEtask) ListByCodebookID(context.Context, int64) ([]etaskclient.Runner, error) {
	return nil, nil
}
func (f *fakeEtask) Dispatch(_ context.Context, a domain.TaskAttempt) (etaskclient.Dispatched, error) {
	f.dispatched = append(f.dispatched, a)
	return etaskclient.Dispatched{ExecutionID: 9, CodebookVersion: 3}, nil
}
func (f *fakeEtask) TerminateExecution(context.Context, int64, string, string) error { return nil }
func (f *fakeEtask) Find(_ context.Context, id int64) (etaskclient.Execution, error) {
	return etaskclient.Execution{ID: id, Status: f.status, Result: `{"ok":true}`}, nil
}
func (f *fakeEtask) Logs(context.Context, int64, int64, int) ([]etaskclient.ExecutionLog, int64, error) {
	return []etaskclient.ExecutionLog{{ID: 1, Content: "hello"}}, 1, nil
}

func TestServiceStart(t *testing.T) {
	testCases := []struct {
		name        string
		req         Request
		runner      etaskclient.Runner
		wantErr     error
		wantTimeout int64
	}{
		{
			name:        "提交试运行并注入试运行标记",
			req:         Request{CodebookID: 1, RunnerID: 2, Args: map[string]any{"env": "test"}, Operator: "alice"},
			runner:      etaskclient.Runner{ID: 2, CodebookID: 1},
			wantTimeout: DefaultMaxExecutionSeconds,
		},
		{name: "未选择执行单元", req: Request{CodebookID: 1}, wantErr: ErrInvalidRequest},
		{
			name:    "超时超过上限",
			req:     Request{CodebookID: 1, RunnerID: 2, MaxExecutionSeconds: MaxExecutionSeconds + 1},
			wantErr: ErrInvalidRequest,
		},
		{
			name:    "入参过大",
			req:     Request{CodebookID: 1, RunnerID: 2, Args: map[string]any{"big": strings.Repeat("x", maxArgsBytes)}},
			wantErr: ErrInvalidRequest,
		},
		{
			name:    "执行单元未绑定脚本",
			req:     Request{CodebookID: 1, RunnerID: 2},
			runner:  etaskclient.Runner{ID: 2, CodebookID: 5},
			wantErr: ErrRunnerMismatch,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeEtask{runner: tc.runner}
			started, err := NewService(fake).Start(context.Background(), tc.req)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				assert.Empty(t, fake.dispatched)
				return
			}
			require.NoError(t, err)
			require.Len(t, fake.dispatched, 1)
			attempt := fake.dispatched[0]
			assert.True(t, strings.HasPrefix(attempt.RequestID, RequestIDPrefix))
			assert.Equal(t, attempt.RequestID, started.RequestID)
			assert.Equal(t, int64(9), started.ExecutionID)
			assert.Equal(t, int64(3), started.CodebookVersion)
			assert.Equal(t, tc.wantTimeout, attempt.MaxExecutionSeconds)
			assert.Equal(t, true, attempt.Input[dryRunFlag])
			assert.Equal(t, "test", attempt.Input["env"])
			assert.Equal(t, "alice", attempt.Input["operator"])
		})
	}
}

func TestServiceResult(t *testing.T) {
	testCases := []struct {
		name         string
		status       string
		wantFinished bool
	}{
		{name: "执行中", status: "RUNNING"},
		{name: "成功", status: "SUCCESS", wantFinished: true},
		{name: "失败", status: "FAILED", wantFinished: true},
		{name: "被终止", status: "CANCELLED", wantFinished: true},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NewService(&fakeEtask{status: tc.status}).Result(context.Background(), 9, 0)
			require.NoError(t, err)
			assert.Equal(t, tc.wantFinished, got.Finished)
			assert.Equal(t, `{"ok":true}`, got.Output)
			assert.Equal(t, int64(1), got.MaxLogID)
			assert.Len(t, got.Logs, 1)
		})
	}
	_, err := NewService(&fakeEtask{}).Result(context.Background(), 0, 0)
	assert.ErrorIs(t, err, ErrInvalidRequest)
}
