package dao

import (
	"context"
	"fmt"
	"time"

	"github.com/Duke1616/eflow/internal/domain"
	"github.com/Duke1616/eiam/pkg/gormx"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Task 是流程自动化节点的持久化实体，不保存执行器配置和日志镜像。
type Task struct {
	ID                 int64  `gorm:"primaryKey;column:id;type:bigint;autoIncrement;comment:'自动化任务主键'"`
	TenantID           int64  `gorm:"column:tenant_id;type:bigint;not null;uniqueIndex:uk_tenant_ticket_node_round,priority:1;index;comment:'租户 ID'"`
	TicketID           int64  `gorm:"column:ticket_id;type:bigint;not null;uniqueIndex:uk_tenant_ticket_node_round,priority:2;index;comment:'关联工单 ID'"`
	NodeID             string `gorm:"column:node_id;type:varchar(128);not null;uniqueIndex:uk_tenant_ticket_node_round,priority:3;comment:'自动化节点 ID'"`
	Round              int    `gorm:"column:round;type:int;not null;default:1;uniqueIndex:uk_tenant_ticket_node_round,priority:4;comment:'节点执行轮次（驳回后重新进入节点时递增）'"`
	InstanceKey        string `gorm:"column:instance_key;type:varchar(64);not null;default:'';index;comment:'流程实例全局唯一标识Key'"`
	NodeName           string `gorm:"column:node_name;type:varchar(250);not null;comment:'自动化节点名称快照'"`
	ProcessVersion     int    `gorm:"column:process_version;type:int;not null;comment:'流程实例版本快照'"`
	Status             uint8  `gorm:"column:status;type:tinyint unsigned;not null;index;comment:'编排状态'"`
	ScheduledAt        int64  `gorm:"column:scheduled_at;type:bigint;not null;index;comment:'计划提交时间'"`
	ExecutionKind      string `gorm:"column:execution_kind;type:varchar(24);not null;default:'PROCESS';index;comment:'任务执行类型'"`
	CompensationNodeID string `gorm:"column:compensation_node_id;type:varchar(128);not null;default:'';comment:'成功动作对应的补偿节点 ID'"`
	CurrentAttemptID   int64  `gorm:"column:current_attempt_id;type:bigint;not null;default:0;index;comment:'当前执行尝试 ID'"`
	AdvancedAt         int64  `gorm:"column:advanced_at;type:bigint;not null;default:0;index;comment:'流程推进完成时间'"`
	LastError          string `gorm:"column:last_error;type:text;comment:'最近编排错误'"`
	CodebookVersion    int64  `gorm:"column:codebook_version;type:bigint;not null;default:0;comment:'首次执行固定的代码模板版本'"`
	Outcome            string `gorm:"column:outcome;type:varchar(16);not null;default:'';comment:'跳过/忽略失败时写入流程的执行结果'"`
	CTime              int64  `gorm:"column:ctime;type:bigint;comment:'创建时间'"`
	UTime              int64  `gorm:"column:utime;type:bigint;comment:'更新时间'"`
}

// TableName 返回新自动化任务表名。
func (Task) TableName() string { return "automation_tasks" }

// TaskDAO 定义自动化任务编排状态的持久化能力。
type TaskDAO interface {
	// Create 创建自动化任务。
	Create(ctx context.Context, task Task) (Task, error)
	// FindByTicketNode 根据关联工单和节点查询任务（核心权威入口）。
	FindByTicketNode(ctx context.Context, ticketID int64, nodeID string) (Task, error)
	// FindByProcessNode 根据流程实例和节点查询任务（向下兼容入口）。
	FindByProcessNode(ctx context.Context, processInstanceID int64, nodeID string) (Task, error)
	// FindByID 根据主键查询任务。
	FindByID(ctx context.Context, id int64) (Task, error)
	// Block 将任务置为需要人工处理的阻塞状态。
	Block(ctx context.Context, id int64, reason string) error
	// BlockUnadvanced 已完成但无法推进流程（如网关无匹配分支）的任务转为阻塞，等待人工重试或跳过
	BlockUnadvanced(ctx context.Context, id int64, reason string) error
	// PrepareRetry 将失败或阻塞任务置为等待重试状态。
	PrepareRetry(ctx context.Context, id int64) error
	// List 分页查询任务。
	List(ctx context.Context, offset, limit int64) ([]Task, error)
	// ListByStatusAfterID 按主键游标查询指定状态任务。
	ListByStatusAfterID(ctx context.Context, status uint8, afterID, limit int64) ([]Task, error)
	// Count 统计任务总数。
	Count(ctx context.Context) (int64, error)
	// ListByTicketID 查询工单下的全部自动化任务。
	ListByTicketID(ctx context.Context, offset, limit int64, ticketID int64) ([]Task, error)
	// CountByTicketID 统计工单下的任务数量。
	CountByTicketID(ctx context.Context, ticketID int64) (int64, error)
	// ListByInstanceID 查询流程实例下的任务（向下兼容）。
	ListByInstanceID(ctx context.Context, offset, limit int64, instanceID int64) ([]Task, error)
	// CountByInstanceID 统计流程实例下的任务数量（向下兼容）。
	CountByInstanceID(ctx context.Context, instanceID int64) (int64, error)
	// ListReady 查询已到计划时间的待提交任务。
	ListReady(ctx context.Context, limit int64) ([]Task, error)
	// ListSucceededUnadvanced 按主键游标查询一批尚未推进流程的成功任务。
	ListSucceededUnadvanced(ctx context.Context, limit, afterID int64) ([]Task, error)
	// MarkAdvanced 标记任务已经推进流程。
	MarkAdvanced(ctx context.Context, id int64) error
	// Skip 将失败/阻塞/已取消的流程任务标记为已跳过，由推进任务按 outcome 继续流转。
	Skip(ctx context.Context, id int64, outcome, reason string) error
	// ListReadyAfter 按 (scheduled_at, id) 游标分页查询已到计划时间的待提交任务。
	ListReadyAfter(ctx context.Context, limit, afterScheduledAt, afterID int64) ([]Task, error)
	// CancelUnstartedByInstance 流程结束后取消仍在等待/失败/阻塞的流程自动化任务，避免残留任务堵塞启动队列。
	CancelUnstartedByInstance(ctx context.Context, instanceKey, reason string) (int64, error)
	// ReleaseNextCompensation 当前没有进行中或失败的补偿任务时，放行排队中的下一个补偿任务。
	ReleaseNextCompensation(ctx context.Context, ticketID int64) (bool, error)
	// PinCodebookVersion 首次执行后固定代码模板版本（已固定时不覆盖）。
	PinCodebookVersion(ctx context.Context, id, version int64) error
}

type gormTaskDAO struct{ db *gorm.DB }

// NewTaskDAO 创建自动化任务 DAO。
func NewTaskDAO(db *gorm.DB) TaskDAO { return &gormTaskDAO{db: db} }

func (g *gormTaskDAO) Create(ctx context.Context, task Task) (Task, error) {
	now := time.Now().UnixMilli()
	task.CTime, task.UTime = now, now
	if task.Status == 0 {
		return Task{}, fmt.Errorf("自动化任务初始状态不能为空")
	}
	err := g.db.WithContext(ctx).Create(&task).Error
	return task, err
}

func (g *gormTaskDAO) FindByTicketNode(ctx context.Context, ticketID int64, nodeID string) (Task, error) {
	var task Task
	err := g.db.WithContext(ctx).
		Where("ticket_id = ? AND node_id = ?", ticketID, nodeID).
		Order("round DESC").
		First(&task).Error
	return task, err
}

func (g *gormTaskDAO) FindByProcessNode(ctx context.Context, processInstanceID int64, nodeID string) (Task, error) {
	var task Task
	instKey := fmt.Sprintf("%d", processInstanceID)
	err := g.db.WithContext(ctx).
		Where("instance_key = ? AND node_id = ?", instKey, nodeID).
		First(&task).Error
	return task, err
}

func (g *gormTaskDAO) FindByID(ctx context.Context, id int64) (Task, error) {
	var task Task
	err := g.db.WithContext(ctx).Where("id = ?", id).First(&task).Error
	return task, err
}

func (g *gormTaskDAO) Block(ctx context.Context, id int64, reason string) error {
	return g.db.WithContext(ctx).Model(&Task{}).
		Where("id = ? AND status IN (?, ?)", id,
			domain.TaskStatusWaiting.ToUint8(), domain.TaskStatusFailed.ToUint8()).
		Updates(map[string]any{
			"status":     domain.TaskStatusBlocked.ToUint8(),
			"last_error": reason, "utime": time.Now().UnixMilli(),
		}).Error
}

func (g *gormTaskDAO) BlockUnadvanced(ctx context.Context, id int64, reason string) error {
	return g.db.WithContext(ctx).Model(&Task{}).
		Where("id = ? AND advanced_at = 0 AND status IN (?, ?)", id,
			domain.TaskStatusSuccess.ToUint8(), domain.TaskStatusSkipped.ToUint8()).
		Updates(map[string]any{
			"status":     domain.TaskStatusBlocked.ToUint8(),
			"last_error": reason, "utime": time.Now().UnixMilli(),
		}).Error
}

func (g *gormTaskDAO) PrepareRetry(ctx context.Context, id int64) error {
	result := g.db.WithContext(ctx).Model(&Task{}).
		Where("id = ? AND status IN (?, ?, ?)", id,
			domain.TaskStatusFailed.ToUint8(), domain.TaskStatusBlocked.ToUint8(),
			domain.TaskStatusCancelled.ToUint8()).
		Updates(map[string]any{
			"status":     domain.TaskStatusWaiting.ToUint8(),
			"last_error": "", "utime": time.Now().UnixMilli(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("自动化任务 %d 状态已变化，无法创建重试", id)
	}
	return nil
}

func (g *gormTaskDAO) List(ctx context.Context, offset, limit int64) ([]Task, error) {
	var tasks []Task
	err := g.db.WithContext(ctx).Order("ctime DESC").Offset(int(offset)).Limit(int(limit)).Find(&tasks).Error
	return tasks, err
}

func (g *gormTaskDAO) ListByStatusAfterID(ctx context.Context, status uint8,
	afterID, limit int64) ([]Task, error) {
	var tasks []Task
	err := g.db.WithContext(ctx).
		Scopes(gormx.IgnoreTenant()).
		Where("status = ? AND id > ?", status, afterID).
		Order("id ASC").Limit(int(limit)).Find(&tasks).Error
	return tasks, err
}

func (g *gormTaskDAO) Count(ctx context.Context) (int64, error) {
	var count int64
	err := g.db.WithContext(ctx).Model(&Task{}).Count(&count).Error
	return count, err
}

func (g *gormTaskDAO) ListByTicketID(ctx context.Context, offset, limit int64, ticketID int64) ([]Task, error) {
	var tasks []Task
	err := g.db.WithContext(ctx).Where("ticket_id = ?", ticketID).
		Order("ctime DESC").Offset(int(offset)).Limit(int(limit)).Find(&tasks).Error
	return tasks, err
}

func (g *gormTaskDAO) CountByTicketID(ctx context.Context, ticketID int64) (int64, error) {
	var count int64
	err := g.db.WithContext(ctx).Model(&Task{}).Where("ticket_id = ?", ticketID).Count(&count).Error
	return count, err
}

func (g *gormTaskDAO) ListByInstanceID(ctx context.Context, offset, limit int64, instanceID int64) ([]Task, error) {
	var tasks []Task
	instKey := fmt.Sprintf("%d", instanceID)
	err := g.db.WithContext(ctx).Where("instance_key = ?", instKey).
		Order("ctime DESC").Offset(int(offset)).Limit(int(limit)).Find(&tasks).Error
	return tasks, err
}

func (g *gormTaskDAO) CountByInstanceID(ctx context.Context, instanceID int64) (int64, error) {
	var count int64
	instKey := fmt.Sprintf("%d", instanceID)
	err := g.db.WithContext(ctx).Model(&Task{}).Where("instance_key = ?", instKey).Count(&count).Error
	return count, err
}

func (g *gormTaskDAO) ListReady(ctx context.Context, limit int64) ([]Task, error) {
	var tasks []Task
	err := g.db.WithContext(ctx).
		Scopes(gormx.IgnoreTenant()).
		Where("status = ? AND scheduled_at <= ?", domain.TaskStatusWaiting.ToUint8(), time.Now().UnixMilli()).
		Order("scheduled_at ASC, ctime ASC").Limit(int(limit)).Find(&tasks).Error
	return tasks, err
}

func (g *gormTaskDAO) ListSucceededUnadvanced(ctx context.Context, limit, afterID int64) ([]Task, error) {
	var tasks []Task
	err := g.db.WithContext(ctx).
		Scopes(gormx.IgnoreTenant()).
		Where("status IN ? AND advanced_at = 0 AND id > ?",
			[]int{int(domain.TaskStatusSuccess), int(domain.TaskStatusSkipped)}, afterID).
		Order("id ASC").Limit(int(limit)).Find(&tasks).Error
	return tasks, err
}

func (g *gormTaskDAO) MarkAdvanced(ctx context.Context, id int64) error {
	now := time.Now().UnixMilli()
	return g.db.WithContext(ctx).Model(&Task{}).
		Scopes(gormx.IgnoreTenant()).
		Where("id = ? AND advanced_at = 0", id).
		Updates(map[string]any{"advanced_at": now, "utime": now}).Error
}

func (g *gormTaskDAO) Skip(ctx context.Context, id int64, outcome, reason string) error {
	result := g.db.WithContext(ctx).Model(&Task{}).
		Where("id = ? AND execution_kind = ? AND status IN ?", id, string(domain.TaskExecutionProcess),
			[]int{int(domain.TaskStatusFailed), int(domain.TaskStatusBlocked),
				int(domain.TaskStatusCancelled)}).
		Updates(map[string]any{
			"status": domain.TaskStatusSkipped.ToUint8(), "outcome": outcome,
			"last_error": reason, "utime": time.Now().UnixMilli(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return domain.ErrTaskNotSkippable
	}
	return nil
}

func (g *gormTaskDAO) ListReadyAfter(ctx context.Context, limit, afterScheduledAt, afterID int64) ([]Task, error) {
	var tasks []Task
	err := g.db.WithContext(ctx).
		Scopes(gormx.IgnoreTenant()).
		Where("status = ? AND scheduled_at <= ?", domain.TaskStatusWaiting.ToUint8(), time.Now().UnixMilli()).
		Where("(scheduled_at > ? OR (scheduled_at = ? AND id > ?))", afterScheduledAt, afterScheduledAt, afterID).
		Order("scheduled_at ASC, id ASC").Limit(int(limit)).Find(&tasks).Error
	return tasks, err
}

func (g *gormTaskDAO) CancelUnstartedByInstance(ctx context.Context, instanceKey, reason string) (int64, error) {
	// 只处理流程任务：补偿任务由撤回状态机管理
	result := g.db.WithContext(ctx).Model(&Task{}).
		Scopes(gormx.IgnoreTenant()).
		Where("instance_key = ? AND execution_kind = ? AND status IN ?", instanceKey,
			string(domain.TaskExecutionProcess), []int{int(domain.TaskStatusWaiting),
				int(domain.TaskStatusFailed), int(domain.TaskStatusBlocked)}).
		Updates(map[string]any{
			"status":     domain.TaskStatusCancelled.ToUint8(),
			"last_error": reason, "utime": time.Now().UnixMilli(),
		})
	return result.RowsAffected, result.Error
}

func (g *gormTaskDAO) ReleaseNextCompensation(ctx context.Context, ticketID int64) (bool, error) {
	released := false
	err := g.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var compensations []Task
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("ticket_id = ? AND execution_kind = ?", ticketID, string(domain.TaskExecutionCompensation)).
			Order("scheduled_at ASC, id ASC").Find(&compensations).Error; err != nil {
			return err
		}
		var next *Task
		for index := range compensations {
			current := &compensations[index]
			if current.Status == domain.TaskStatusSuccess.ToUint8() {
				continue
			}
			if current.ScheduledAt < domain.CompensationGateAt ||
				current.Status != domain.TaskStatusWaiting.ToUint8() {
				// 还有补偿在执行、等待或失败待人工处理：保持顺序，不放行后续补偿
				return nil
			}
			if next == nil {
				next = current
			}
		}
		if next == nil {
			return nil
		}
		now := time.Now().UnixMilli()
		result := tx.Model(&Task{}).Where("id = ? AND scheduled_at >= ?", next.ID, domain.CompensationGateAt).
			Updates(map[string]any{"scheduled_at": now, "utime": now})
		released = result.RowsAffected > 0
		return result.Error
	})
	return released, err
}

func (g *gormTaskDAO) PinCodebookVersion(ctx context.Context, id, version int64) error {
	if version <= 0 {
		return nil
	}
	return g.db.WithContext(ctx).Model(&Task{}).
		Where("id = ? AND codebook_version = 0", id).
		Updates(map[string]any{"codebook_version": version, "utime": time.Now().UnixMilli()}).Error
}
