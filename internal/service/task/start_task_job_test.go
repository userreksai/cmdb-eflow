package task

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Duke1616/eflow/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestStartTaskJobLimitsConcurrency(t *testing.T) {
	testCases := []struct {
		name        string
		concurrency int
	}{
		{name: "单执行槽串行启动", concurrency: 1},
		{name: "两个执行槽并行启动", concurrency: 2},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			tasks := make([]domain.Task, 5)
			for index := range tasks {
				tasks[index].ID = int64(index + 1)
			}
			svc := &startTaskServiceStub{tasks: tasks}
			job := NewStartTaskJob(svc, 10, testCase.concurrency, time.Minute, time.Second)

			err := job.run(context.Background())

			require.NoError(t, err)
			require.Equal(t, int32(len(tasks)), svc.calls.Load())
			require.LessOrEqual(t, svc.maximum.Load(), int32(testCase.concurrency))
		})
	}
}

type startTaskServiceStub struct {
	Service
	tasks   []domain.Task
	current atomic.Int32
	maximum atomic.Int32
	calls   atomic.Int32
	pages   atomic.Int32
}

func (s *startTaskServiceStub) ListReadyTasksAfter(_ context.Context, limit, afterScheduledAt,
	afterID int64) ([]domain.Task, error) {
	s.pages.Add(1)
	result := make([]domain.Task, 0, limit)
	for _, task := range s.tasks {
		if task.ScheduledAt < afterScheduledAt || (task.ScheduledAt == afterScheduledAt && task.ID <= afterID) {
			continue
		}
		result = append(result, task)
		if int64(len(result)) == limit {
			break
		}
	}
	return result, nil
}

func (s *startTaskServiceStub) StartTask(context.Context, int64) error {
	s.calls.Add(1)
	current := s.current.Add(1)
	for {
		previous := s.maximum.Load()
		if current <= previous || s.maximum.CompareAndSwap(previous, current) {
			break
		}
	}
	time.Sleep(10 * time.Millisecond)
	s.current.Add(-1)
	return nil
}

func TestStartTaskJobPagesPastStuckTasks(t *testing.T) {
	testCases := []struct {
		name      string
		total     int
		limit     int64
		wantPages int32
	}{
		{name: "首页启动不了的任务不会挡住后续到期任务", total: 7, limit: 3, wantPages: 3},
		{name: "恰好整页时多查一页确认结束", total: 6, limit: 3, wantPages: 3},
		{name: "不足一页只查一次", total: 2, limit: 3, wantPages: 1},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			tasks := make([]domain.Task, tc.total)
			for index := range tasks {
				// 启动桩不改变任务状态，模拟永远启动不了的残留任务
				tasks[index] = domain.Task{ID: int64(index + 1), ScheduledAt: int64(index / 2)}
			}
			svc := &startTaskServiceStub{tasks: tasks}
			job := NewStartTaskJob(svc, tc.limit, 2, time.Minute, time.Second)

			require.NoError(t, job.run(context.Background()))
			require.Equal(t, int32(tc.total), svc.calls.Load())
			require.Equal(t, tc.wantPages, svc.pages.Load())
		})
	}
}
