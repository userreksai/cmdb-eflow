package workflow

import (
	"context"

	"github.com/Duke1616/eflow/internal/domain"
	"github.com/Duke1616/eflow/internal/pkg/flowdsl"
)

// referencePageSize 扫描流程定义的分页大小
const referencePageSize int64 = 200

// FindAutomationReferences 查询引用指定执行单元或脚本的流程自动化节点（含补偿节点），
// 供删除执行单元 / 脚本前提示，避免删除后相关工单运行到该节点才阻塞。
func (s *workflowService) FindAutomationReferences(ctx context.Context, runnerID,
	codebookID int64) ([]domain.AutomationReference, error) {
	if runnerID <= 0 && codebookID <= 0 {
		return nil, nil
	}
	refs := make([]domain.AutomationReference, 0)
	for offset := int64(0); ; offset += referencePageSize {
		workflows, err := s.repo.List(ctx, offset, referencePageSize)
		if err != nil {
			return nil, err
		}
		for _, wf := range workflows {
			refs = append(refs, automationReferences(wf, runnerID, codebookID)...)
		}
		if int64(len(workflows)) < referencePageSize {
			return refs, nil
		}
	}
}

func automationReferences(wf domain.Workflow, runnerID, codebookID int64) []domain.AutomationReference {
	graph, err := flowdsl.Parse(wf.FlowData)
	if err != nil {
		return nil
	}
	var refs []domain.AutomationReference
	for _, node := range graph.GetOrderedNodes() {
		cfg, ok := node.AsAutoTask()
		if !ok || cfg == nil {
			continue
		}
		if (runnerID > 0 && cfg.RunnerID == runnerID) || (codebookID > 0 && cfg.CodebookID == codebookID) {
			refs = append(refs, domain.AutomationReference{
				WorkflowID: wf.Id, WorkflowName: wf.Name, NodeID: node.ID, NodeName: node.Name,
			})
		}
	}
	return refs
}
