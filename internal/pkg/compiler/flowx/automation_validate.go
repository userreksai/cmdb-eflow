package flowx

import (
	"fmt"

	"github.com/Duke1616/eflow/internal/pkg/flowdsl"
	"github.com/samber/lo"
)

// reservedOutputKeys 运行时注入脚本入参的系统变量，输出变量名不能与之同名
var reservedOutputKeys = flowdsl.SystemInputKeys

// validateAutomationNode 发布时校验自动化节点配置，避免运行时才阻塞或撤回时整单失败
func validateAutomationNode(graph flowdsl.IGraph, node *flowdsl.Node) error {
	cfg, ok := node.AsAutoTask()
	if !ok || cfg == nil || cfg.CodebookID <= 0 {
		return fmt.Errorf("自动化节点「%s」未选择脚本", node.Name)
	}
	if cfg.RunnerID <= 0 {
		return fmt.Errorf("自动化节点「%s」未选择默认执行单元（动态路由未命中时使用）", node.Name)
	}
	if err := cfg.ValidateExecutionPolicy(); err != nil {
		return fmt.Errorf("自动化节点「%s」: %w", node.Name, err)
	}
	if err := cfg.ValidateInputFields(); err != nil {
		return fmt.Errorf("自动化节点「%s」: %w", node.Name, err)
	}
	if err := validateCompensationNode(graph, node, cfg.CompensationNodeID); err != nil {
		return err
	}
	if cfg.Schedule != nil {
		if err := cfg.Schedule.Validate(); err != nil {
			return fmt.Errorf("自动化节点「%s」执行计划配置错误: %w", node.Name, err)
		}
	}
	return validateOutputKey(graph, node, cfg.ResolveOutputKey(node.ID))
}

func validateCompensationNode(graph flowdsl.IGraph, node *flowdsl.Node, compensationID string) error {
	if compensationID == "" {
		return nil
	}
	if compensationID == node.ID {
		return fmt.Errorf("自动化节点「%s」不能将自身配置为补偿节点", node.Name)
	}
	target, ok := graph.GetNode(compensationID)
	if !ok || target.Type != flowdsl.NodeAutoTask {
		return fmt.Errorf("自动化节点「%s」配置的补偿节点 %s 不存在或不是自动化节点", node.Name, compensationID)
	}
	if targetCfg, isAuto := target.AsAutoTask(); !isAuto || targetCfg == nil || targetCfg.CodebookID <= 0 {
		return fmt.Errorf("自动化节点「%s」的补偿节点「%s」未选择脚本", node.Name, target.Name)
	}
	return nil
}

func validateOutputKey(graph flowdsl.IGraph, node *flowdsl.Node, key string) error {
	if lo.Contains(reservedOutputKeys, key) {
		return fmt.Errorf("自动化节点「%s」的输出变量名 %s 与系统变量冲突", node.Name, key)
	}
	for _, other := range graph.GetOrderedNodes() {
		if other.ID == node.ID || other.Type != flowdsl.NodeAutoTask {
			continue
		}
		if otherCfg, ok := other.AsAutoTask(); ok && otherCfg != nil && otherCfg.ResolveOutputKey(other.ID) == key {
			return fmt.Errorf("自动化节点「%s」与「%s」的输出变量名 %s 重复", node.Name, other.Name, key)
		}
	}
	return nil
}

// validateDefaultEdges 同一节点最多一条默认分支，且只能从分支网关引出
func validateDefaultEdges(graph flowdsl.IGraph) error {
	counts := map[string]int{}
	for _, edge := range graph.GetEdges() {
		if !edge.IsDefault {
			continue
		}
		counts[edge.Source]++
		if counts[edge.Source] > 1 {
			return fmt.Errorf("节点 %s 配置了多条默认分支，最多只能有一条", sourceName(graph, edge.Source))
		}
	}
	return nil
}

func sourceName(graph flowdsl.IGraph, id string) string {
	if node, ok := graph.GetNode(id); ok && node.Name != "" {
		return "「" + node.Name + "」"
	}
	return id
}
