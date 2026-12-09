package task

import "github.com/Duke1616/eflow/internal/domain"

type Page struct {
	Offset int64 `json:"offset"`
	Limit  int64 `json:"limit"`
}

type ListTaskReq struct{ Page }

type ListTaskByTicketIDReq struct {
	TicketID int64 `json:"ticket_id"`
	Page
}

type RetryReq struct {
	ID int64 `json:"id"`
}

type TerminateReq struct {
	ID     int64  `json:"id"`
	Reason string `json:"reason"`
}

type SkipReq struct {
	ID     int64  `json:"id"`
	Reason string `json:"reason"`
}

type ListAttemptsReq struct {
	TaskID int64 `json:"task_id"`
}

type LogsReq struct {
	AttemptID int64 `json:"attempt_id"`
	MinID     int64 `json:"min_id"`
	Limit     int   `json:"limit"`
}

type Task struct {
	ID                  int64  `json:"id"`
	TicketID            int64  `json:"ticket_id"`
	EngineType          string `json:"engine_type"`
	ProcessInstanceID   int64  `json:"process_instance_id"`
	NodeID              string `json:"node_id"`
	NodeName            string `json:"node_name"`
	ProcessVersion      int    `json:"process_version"`
	Status              uint8  `json:"status"`
	Phase               string `json:"phase"`
	ScheduledAt         int64  `json:"scheduled_at"`
	OriginalScheduledAt int64  `json:"original_scheduled_at"`
	CompensationNodeID  string `json:"compensation_node_id"`
	IsCompensation      bool   `json:"is_compensation"`
	CurrentAttemptID    int64  `json:"current_attempt_id"`
	AdvancedAt          int64  `json:"advanced_at"`
	CancelledAt         int64  `json:"cancelled_at"`
	LastError           string `json:"last_error"`
	Round               int    `json:"round"`
	CodebookVersion     int64  `json:"codebook_version"`
	Outcome             string `json:"outcome"`
	CTime               int64  `json:"ctime"`
	UTime               int64  `json:"utime"`
}

type Attempt struct {
	ID              int64           `json:"id"`
	TaskID          int64           `json:"task_id"`
	AttemptNo       int             `json:"attempt_no"`
	RequestID       string          `json:"request_id"`
	DefaultRunnerID int64           `json:"default_runner_id"`
	RunnerID        int64           `json:"runner_id"`
	RouteRuleID     int64           `json:"route_rule_id"`
	ExecutionID     int64           `json:"execution_id"`
	Status          string          `json:"status"`
	Input           domain.TaskArgs `json:"input"`
	Output          string          `json:"output"`
	Error           string          `json:"error"`
	SubmittedAt     int64           `json:"submitted_at"`
	CompletedAt     int64           `json:"completed_at"`
	CodebookVersion int64           `json:"codebook_version"`
	CTime           int64           `json:"ctime"`
	UTime           int64           `json:"utime"`
}

type ExecutionLog struct {
	ID      int64  `json:"id"`
	Time    int64  `json:"time"`
	Content string `json:"content"`
}

type RetrieveTasks struct {
	Total int64  `json:"total"`
	Tasks []Task `json:"tasks"`
}

type ListAttemptsResp struct {
	Attempts []Attempt `json:"attempts"`
}

type LogsResp struct {
	Logs  []ExecutionLog `json:"logs"`
	MaxID int64          `json:"max_id"`
}

// DryRunReq 脚本试运行请求
type DryRunReq struct {
	CodebookID          int64          `json:"codebook_id"`
	RunnerID            int64          `json:"runner_id"`
	Args                map[string]any `json:"args"`
	MaxExecutionSeconds int64          `json:"max_execution_seconds"`
}

// DryRunResp 试运行已提交
type DryRunResp struct {
	RequestID       string `json:"request_id"`
	ExecutionID     int64  `json:"execution_id"`
	CodebookVersion int64  `json:"codebook_version"`
}

// DryRunResultReq 查询试运行结果
type DryRunResultReq struct {
	ExecutionID int64 `json:"execution_id"`
	MinID       int64 `json:"min_id"`
}

// DryRunResultResp 试运行状态、输出与增量日志
type DryRunResultResp struct {
	Status   string         `json:"status"`
	Finished bool           `json:"finished"`
	Output   string         `json:"output"`
	Logs     []ExecutionLog `json:"logs"`
	MaxID    int64          `json:"max_id"`
}
