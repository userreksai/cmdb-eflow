// Package dryrun 脚本库试运行：在指定执行单元上用测试入参执行一次脚本并查看日志与输出。
//
// 与 Jenkins "Replay"、Rundeck "Run Job Now" 类似：试运行是一次真实执行（会产生脚本副作用），
// 只是不挂在任何工单上。请求标识以 dryrun: 开头，ecmdb-task 据此不回传终态，eflow 也不会把结果写回自动化任务。
package dryrun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	etaskclient "github.com/Duke1616/eflow/internal/client/etask"
	"github.com/Duke1616/eflow/internal/domain"
	"github.com/google/uuid"
)

const (
	// RequestIDPrefix 试运行请求标识前缀，与 ecmdb-task internal/workflow.dryRunRequestPrefix 保持一致
	RequestIDPrefix = "dryrun:"
	// DefaultMaxExecutionSeconds 未指定时的最长执行时间
	DefaultMaxExecutionSeconds int64 = 300
	// MaxExecutionSeconds 试运行允许的最长执行时间上限
	MaxExecutionSeconds int64 = 1800
	// maxArgsBytes 测试入参序列化后的大小上限
	maxArgsBytes = 64 * 1024
	// maxLogPage 单次读取日志条数
	maxLogPage = 1000
	// dryRunFlag 注入脚本入参的试运行标记，脚本可据此跳过危险操作
	dryRunFlag = "dry_run"
)

var (
	// ErrInvalidRequest 试运行参数不合法
	ErrInvalidRequest = errors.New("试运行参数不合法")
	// ErrRunnerMismatch 执行单元未绑定所选脚本
	ErrRunnerMismatch = errors.New("执行单元未绑定所选脚本")
)

// Request 试运行请求
type Request struct {
	CodebookID          int64
	RunnerID            int64
	Args                map[string]any
	MaxExecutionSeconds int64
	Operator            string
}

// Started 试运行已提交
type Started struct {
	RequestID       string
	ExecutionID     int64
	CodebookVersion int64
}

// Result 试运行当前状态与增量日志
type Result struct {
	Status   string
	Finished bool
	Output   string
	Logs     []etaskclient.ExecutionLog
	MaxLogID int64
}

// Service 脚本试运行
type Service interface {
	Start(ctx context.Context, req Request) (Started, error)
	Result(ctx context.Context, executionID, minLogID int64) (Result, error)
}

type service struct {
	etask etaskclient.Client
}

// NewService 创建脚本试运行服务
func NewService(etask etaskclient.Client) Service {
	return &service{etask: etask}
}

func (s *service) Start(ctx context.Context, req Request) (Started, error) {
	if req.RunnerID <= 0 || req.CodebookID <= 0 {
		return Started{}, fmt.Errorf("%w: 必须选择脚本和执行单元", ErrInvalidRequest)
	}
	timeout := req.MaxExecutionSeconds
	if timeout <= 0 {
		timeout = DefaultMaxExecutionSeconds
	}
	if timeout > MaxExecutionSeconds {
		return Started{}, fmt.Errorf("%w: 最长执行时间不能超过 %d 秒", ErrInvalidRequest, MaxExecutionSeconds)
	}
	args := make(domain.TaskArgs, len(req.Args)+2)
	for k, v := range req.Args {
		args[k] = v
	}
	args[dryRunFlag] = true
	if req.Operator != "" {
		args["operator"] = req.Operator
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return Started{}, fmt.Errorf("%w: 入参无法序列化: %v", ErrInvalidRequest, err)
	}
	if len(raw) > maxArgsBytes {
		return Started{}, fmt.Errorf("%w: 入参不能超过 %d KB", ErrInvalidRequest, maxArgsBytes/1024)
	}

	runner, err := s.etask.FindByID(ctx, req.RunnerID)
	if err != nil {
		return Started{}, fmt.Errorf("查询执行单元失败: %w", err)
	}
	if runner.CodebookID != req.CodebookID {
		return Started{}, fmt.Errorf("%w: 执行单元 %d 未绑定脚本 %d", ErrRunnerMismatch, req.RunnerID, req.CodebookID)
	}

	requestID := RequestIDPrefix + uuid.NewString()
	dispatched, err := s.etask.Dispatch(ctx, domain.TaskAttempt{
		RequestID: requestID, RunnerID: req.RunnerID, Input: args, MaxExecutionSeconds: timeout,
	})
	if err != nil {
		return Started{}, err
	}
	return Started{
		RequestID: requestID, ExecutionID: dispatched.ExecutionID, CodebookVersion: dispatched.CodebookVersion,
	}, nil
}

func (s *service) Result(ctx context.Context, executionID, minLogID int64) (Result, error) {
	if executionID <= 0 {
		return Result{}, fmt.Errorf("%w: 执行 ID 不能为空", ErrInvalidRequest)
	}
	execution, err := s.etask.Find(ctx, executionID)
	if err != nil {
		return Result{}, fmt.Errorf("查询试运行状态失败: %w", err)
	}
	logs, maxID, err := s.etask.Logs(ctx, executionID, minLogID, maxLogPage)
	if err != nil {
		return Result{}, fmt.Errorf("查询试运行日志失败: %w", err)
	}
	return Result{
		Status:   execution.Status,
		Finished: isFinished(execution.Status),
		Output:   execution.Result,
		Logs:     logs,
		MaxLogID: maxID,
	}, nil
}

// isFinished 终态：成功、失败、被终止（可重试 / 可重调度失败在试运行中同样视为结束，试运行不做重试）
func isFinished(status string) bool {
	switch status {
	case "SUCCESS", "FAILED", "CANCELLED", "FAILED_RETRYABLE", "FAILED_RESCHEDULABLE":
		return true
	default:
		return false
	}
}
