package task

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Duke1616/eflow/internal/domain"
	"github.com/Duke1616/eflow/internal/pkg/flowdsl"
	"github.com/gotomicro/ego/core/elog"
)

// maxOutputBytes 写入流程变量的单个节点输出上限：流程变量随实例持久化，过大的输出只保留摘要，完整内容在执行尝试中查看
const maxOutputBytes = 64 * 1024

// outcomeField 每个节点输出对象中固定带上的执行结果字段
const outcomeField = "outcome"

// AdvanceVariables 推进流程时写入实例变量的节点输出：{output_key: {...脚本结果, outcome}}。
//
// 与 GitHub Actions 的 steps.<id>.outputs 一致：输出按节点命名空间隔离，网关条件用
// <output_key>.<字段> 引用（如 build.version、check.outcome == "failure"），不会覆盖表单字段。
func (s *taskService) AdvanceVariables(ctx context.Context, task domain.Task) (domain.Variables, error) {
	ticket, err := s.tickets.GetByID(ctx, task.TicketID)
	if err != nil {
		return nil, fmt.Errorf("查询工单失败: %w", err)
	}
	graph, err := s.loadGraph(ctx, task, ticket)
	if err != nil {
		return nil, err
	}
	automation, err := automationConfig(graph, task.NodeID)
	if err != nil {
		return nil, err
	}
	output, err := s.taskOutput(ctx, task)
	if err != nil {
		return nil, err
	}
	vars := domain.NewVariables()
	vars[automation.ResolveOutputKey(task.NodeID)] = output
	return vars, nil
}

// taskOutput 读取任务当前执行尝试的结构化输出并附加 outcome
func (s *taskService) taskOutput(ctx context.Context, task domain.Task) (map[string]any, error) {
	out := map[string]any{}
	if task.Status == domain.TaskStatusSuccess && task.CurrentAttemptID > 0 {
		attempt, err := s.attempts.FindByID(ctx, task.CurrentAttemptID)
		if err != nil {
			return nil, fmt.Errorf("查询执行尝试失败: %w", err)
		}
		out = parseOutput(attempt.Output)
	}
	out[outcomeField] = task.ResolvedOutcome()
	return out, nil
}

// attachUpstreamOutputs 把本工单已完成的其它自动化节点输出放进脚本入参（同一节点取最新一轮），
// 后续脚本即可读取上一步的结果，例如构建脚本返回的版本号。表单字段同名时以表单为准。
func (s *taskService) attachUpstreamOutputs(ctx context.Context, task domain.Task, graph flowdsl.IGraph,
	input domain.TaskArgs) {
	tasks, err := s.tasks.ListByTicketID(ctx, 0, 1000, task.TicketID)
	if err != nil {
		s.logger.Warn("查询上游自动化节点输出失败", elog.Int64("taskID", task.ID), elog.FieldErr(err))
		return
	}
	latest := map[string]domain.Task{}
	for _, t := range tasks {
		if t.ExecutionKind != domain.TaskExecutionProcess || t.NodeID == task.NodeID {
			continue
		}
		if cur, ok := latest[t.NodeID]; !ok || t.Round > cur.Round {
			latest[t.NodeID] = t
		}
	}
	for nodeID, t := range latest {
		if t.Status != domain.TaskStatusSuccess && t.Status != domain.TaskStatusSkipped {
			continue
		}
		automation, cfgErr := automationConfig(graph, nodeID)
		if cfgErr != nil {
			continue
		}
		key := automation.ResolveOutputKey(nodeID)
		if _, exists := input[key]; exists {
			continue
		}
		output, outErr := s.taskOutput(ctx, t)
		if outErr != nil {
			s.logger.Warn("读取上游自动化节点输出失败", elog.Int64("taskID", t.ID), elog.FieldErr(outErr))
			continue
		}
		input[key] = output
	}
}

func automationConfig(graph flowdsl.IGraph, nodeID string) (flowdsl.AutoTaskConfig, error) {
	node, ok := graph.GetNode(nodeID)
	if !ok {
		return flowdsl.AutoTaskConfig{}, fmt.Errorf("自动化节点 %s 不存在", nodeID)
	}
	cfg, isAuto := node.AsAutoTask()
	if !isAuto || cfg == nil {
		return flowdsl.AutoTaskConfig{}, fmt.Errorf("节点 %s 不是自动化节点", nodeID)
	}
	return *cfg, nil
}

// parseOutput 解析脚本经结果通道（FD 3）输出的 JSON 对象；非对象结果放在 raw 字段里
func parseOutput(raw string) map[string]any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return map[string]any{}
	}
	if len(raw) > maxOutputBytes {
		return map[string]any{"truncated": true}
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err == nil && obj != nil {
		return obj
	}
	return map[string]any{"raw": raw}
}
