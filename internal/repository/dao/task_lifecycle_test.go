package dao

import (
	"context"
	"testing"

	"github.com/Duke1616/eflow/internal/domain"
	"github.com/Duke1616/eiam/pkg/ctxutil"
	"github.com/Duke1616/eiam/pkg/gormx"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func newTaskTestDB(t *testing.T, tasks ...Task) (*gorm.DB, context.Context) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		NamingStrategy: schema.NamingStrategy{SingularTable: true},
	})
	require.NoError(t, err)
	require.NoError(t, db.Use(gormx.NewTenantPlugin()))
	require.NoError(t, db.AutoMigrate(&Task{}))
	ctx := ctxutil.WithTenantID(context.Background(), 1)
	for i := range tasks {
		if tasks[i].TenantID == 0 {
			tasks[i].TenantID = 1
		}
		if tasks[i].Round == 0 {
			tasks[i].Round = 1
		}
		if tasks[i].ExecutionKind == "" {
			tasks[i].ExecutionKind = string(domain.TaskExecutionProcess)
		}
		require.NoError(t, db.WithContext(ctx).Create(&tasks[i]).Error)
	}
	return db, ctx
}

func taskStatus(t *testing.T, db *gorm.DB, ctx context.Context, id int64) Task {
	t.Helper()
	var task Task
	require.NoError(t, db.WithContext(ctx).Where("id = ?", id).First(&task).Error)
	return task
}

func TestTaskDAOSkip(t *testing.T) {
	testCases := []struct {
		name    string
		status  domain.TaskStatus
		kind    domain.TaskExecutionKind
		wantErr error
	}{
		{name: "阻塞任务可跳过", status: domain.TaskStatusBlocked, kind: domain.TaskExecutionProcess},
		{name: "失败任务可跳过", status: domain.TaskStatusFailed, kind: domain.TaskExecutionProcess},
		{name: "运行中任务不可跳过", status: domain.TaskStatusRunning, kind: domain.TaskExecutionProcess, wantErr: domain.ErrTaskNotSkippable},
		{name: "补偿任务不可跳过", status: domain.TaskStatusFailed, kind: domain.TaskExecutionCompensation, wantErr: domain.ErrTaskNotSkippable},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			db, ctx := newTaskTestDB(t, Task{ID: 1, TicketID: 1, NodeID: "n", Status: tc.status.ToUint8(),
				ExecutionKind: string(tc.kind)})

			err := NewTaskDAO(db).Skip(ctx, 1, domain.TaskOutcomeSkipped, "人工跳过")

			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			got := taskStatus(t, db, ctx, 1)
			require.Equal(t, domain.TaskStatusSkipped.ToUint8(), got.Status)
			require.Equal(t, domain.TaskOutcomeSkipped, got.Outcome)
		})
	}
}

func TestTaskDAOBlockUnadvancedAndListSucceeded(t *testing.T) {
	db, ctx := newTaskTestDB(t,
		Task{ID: 1, TicketID: 1, NodeID: "a", Status: domain.TaskStatusSuccess.ToUint8()},
		Task{ID: 2, TicketID: 1, NodeID: "b", Status: domain.TaskStatusSkipped.ToUint8()},
		Task{ID: 3, TicketID: 1, NodeID: "c", Status: domain.TaskStatusSuccess.ToUint8(), AdvancedAt: 1},
		Task{ID: 4, TicketID: 1, NodeID: "d", Status: domain.TaskStatusFailed.ToUint8()},
	)
	taskDAO := NewTaskDAO(db)

	tasks, err := taskDAO.ListSucceededUnadvanced(ctx, 10, 0)
	require.NoError(t, err)
	ids := make([]int64, 0, len(tasks))
	for _, task := range tasks {
		ids = append(ids, task.ID)
	}
	require.Equal(t, []int64{1, 2}, ids, "成功与已跳过且未推进的任务都需要推进流程")

	require.NoError(t, taskDAO.BlockUnadvanced(ctx, 1, "无可用分支"))
	require.NoError(t, taskDAO.BlockUnadvanced(ctx, 3, "无可用分支"))
	require.Equal(t, domain.TaskStatusBlocked.ToUint8(), taskStatus(t, db, ctx, 1).Status)
	require.Equal(t, domain.TaskStatusSuccess.ToUint8(), taskStatus(t, db, ctx, 3).Status, "已推进的任务不受影响")
}

func TestTaskDAOCancelUnstartedByInstance(t *testing.T) {
	db, ctx := newTaskTestDB(t,
		Task{ID: 1, TicketID: 1, NodeID: "a", InstanceKey: "inst", Status: domain.TaskStatusWaiting.ToUint8()},
		Task{ID: 2, TicketID: 1, NodeID: "b", InstanceKey: "inst", Status: domain.TaskStatusBlocked.ToUint8()},
		Task{ID: 3, TicketID: 1, NodeID: "c", InstanceKey: "inst", Status: domain.TaskStatusRunning.ToUint8()},
		Task{ID: 4, TicketID: 1, NodeID: "d", InstanceKey: "inst", Status: domain.TaskStatusWaiting.ToUint8(),
			ExecutionKind: string(domain.TaskExecutionCompensation)},
		Task{ID: 5, TicketID: 2, NodeID: "a", InstanceKey: "other", Status: domain.TaskStatusWaiting.ToUint8()},
	)

	count, err := NewTaskDAO(db).CancelUnstartedByInstance(context.Background(), "inst", "流程已结束")

	require.NoError(t, err)
	require.Equal(t, int64(2), count)
	want := map[int64]domain.TaskStatus{
		1: domain.TaskStatusCancelled, 2: domain.TaskStatusCancelled, 3: domain.TaskStatusRunning,
		4: domain.TaskStatusWaiting, 5: domain.TaskStatusWaiting,
	}
	for id, status := range want {
		require.Equal(t, status.ToUint8(), taskStatus(t, db, ctx, id).Status, "task %d", id)
	}
}

func TestTaskDAOReleaseNextCompensation(t *testing.T) {
	compensation := string(domain.TaskExecutionCompensation)
	gate := domain.CompensationGateAt
	testCases := []struct {
		name         string
		tasks        []Task
		wantReleased bool
		wantReady    int64
	}{
		{
			name: "前序补偿成功后放行序号最小的排队补偿",
			tasks: []Task{
				{ID: 1, NodeID: "c1", Status: domain.TaskStatusSuccess.ToUint8(), ScheduledAt: 10},
				{ID: 2, NodeID: "c2", Status: domain.TaskStatusWaiting.ToUint8(), ScheduledAt: gate + 2},
				{ID: 3, NodeID: "c3", Status: domain.TaskStatusWaiting.ToUint8(), ScheduledAt: gate + 1},
			},
			wantReleased: true, wantReady: 3,
		},
		{
			name: "前序补偿仍在执行时不放行",
			tasks: []Task{
				{ID: 1, NodeID: "c1", Status: domain.TaskStatusRunning.ToUint8(), ScheduledAt: 10},
				{ID: 2, NodeID: "c2", Status: domain.TaskStatusWaiting.ToUint8(), ScheduledAt: gate + 1},
			},
		},
		{
			name: "前序补偿失败时停止，等待人工处理",
			tasks: []Task{
				{ID: 1, NodeID: "c1", Status: domain.TaskStatusFailed.ToUint8(), ScheduledAt: 10},
				{ID: 2, NodeID: "c2", Status: domain.TaskStatusWaiting.ToUint8(), ScheduledAt: gate + 1},
			},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			for i := range tc.tasks {
				tc.tasks[i].TicketID = 9
				tc.tasks[i].ExecutionKind = compensation
			}
			db, ctx := newTaskTestDB(t, tc.tasks...)

			released, err := NewTaskDAO(db).ReleaseNextCompensation(ctx, 9)

			require.NoError(t, err)
			require.Equal(t, tc.wantReleased, released)
			if tc.wantReady > 0 {
				require.Less(t, taskStatus(t, db, ctx, tc.wantReady).ScheduledAt, gate)
			}
		})
	}
}

func TestTaskDAOListReadyAfter(t *testing.T) {
	db, ctx := newTaskTestDB(t,
		Task{ID: 1, TicketID: 1, NodeID: "a", Status: domain.TaskStatusWaiting.ToUint8(), ScheduledAt: 1},
		Task{ID: 2, TicketID: 1, NodeID: "b", Status: domain.TaskStatusWaiting.ToUint8(), ScheduledAt: 1},
		Task{ID: 3, TicketID: 1, NodeID: "c", Status: domain.TaskStatusWaiting.ToUint8(), ScheduledAt: 2},
		Task{ID: 4, TicketID: 1, NodeID: "d", Status: domain.TaskStatusWaiting.ToUint8(), ScheduledAt: domain.CompensationGateAt},
	)
	taskDAO := NewTaskDAO(db)

	first, err := taskDAO.ListReadyAfter(ctx, 2, 0, 0)
	require.NoError(t, err)
	require.Len(t, first, 2)
	second, err := taskDAO.ListReadyAfter(ctx, 2, first[1].ScheduledAt, first[1].ID)
	require.NoError(t, err)
	require.Len(t, second, 1)
	require.Equal(t, int64(3), second[0].ID, "游标翻页不重复不遗漏，未到时间的任务不返回")
}
