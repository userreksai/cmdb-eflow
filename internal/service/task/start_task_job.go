package task

import (
	"context"
	"time"

	"github.com/Duke1616/eflow/internal/domain"
	"github.com/gotomicro/ego/core/elog"
	"golang.org/x/sync/errgroup"
)

// StartTaskJob 就绪任务周期性自动派发后台任务
type StartTaskJob struct {
	svc         Service
	limit       int64
	concurrency int
	interval    time.Duration
	taskTimeout time.Duration
	logger      *elog.Component
}

// NewStartTaskJob 实例化就绪任务自动下派任务
func NewStartTaskJob(svc Service, limit int64, concurrency int,
	interval, taskTimeout time.Duration) *StartTaskJob {
	return &StartTaskJob{
		svc: svc, limit: limit, concurrency: concurrency,
		interval: interval, taskTimeout: taskTimeout, logger: elog.DefaultLogger,
	}
}

// Start 启动就绪任务自动下发周期轮询协程
func (j *StartTaskJob) Start(ctx context.Context) {
	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()
	for {
		if err := j.run(ctx); err != nil {
			j.logger.Error("就绪任务启动失败", elog.FieldErr(err))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (j *StartTaskJob) run(ctx context.Context) error {
	// 按 (scheduled_at, id) 游标翻页扫描全部到期任务：启动不了的任务（如等待人工处理前的异常数据）
	// 不会永远占据第一页，导致后面新的延迟/定时任务饿死
	var afterScheduledAt, afterID int64
	for {
		tasks, err := j.svc.ListReadyTasksAfter(ctx, j.limit, afterScheduledAt, afterID)
		if err != nil {
			return err
		}
		j.startBatch(ctx, tasks)
		if int64(len(tasks)) < j.limit {
			return nil
		}
		last := tasks[len(tasks)-1]
		afterScheduledAt, afterID = last.ScheduledAt, last.ID
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

func (j *StartTaskJob) startBatch(ctx context.Context, tasks []domain.Task) {
	var group errgroup.Group
	group.SetLimit(j.concurrency)
	for _, task := range tasks {
		taskID := task.ID
		tenantID := task.TenantID
		group.Go(func() error {
			taskCtx, cancel := context.WithTimeout(ctx, j.taskTimeout)
			defer cancel()
			if startErr := j.svc.StartTask(tenantContext(taskCtx, tenantID), taskID); startErr != nil {
				j.logger.Error("任务启动失败", elog.FieldErr(startErr), elog.Int64("taskID", taskID))
			}
			return nil
		})
	}
	_ = group.Wait()
}
