package kernel

import (
	"testing"

	"github.com/Duke1616/eflow/pkg/flowx/model"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExecutionPlan_CalculateTransition_DefaultBranch(t *testing.T) {
	// 拓扑: deploy(自动化) -> xor -> [rollback(deploy.outcome == failure), notify(默认分支)]
	def := model.ProcessDefinition{
		Key:     "test_default_branch",
		Name:    "默认分支与节点输出条件",
		Version: 1,
		Nodes: []model.NodeSpec{
			{ID: "xor", Type: model.NodeGatewayExclusive, Name: "按部署结果分流"},
			{ID: "rollback", Type: model.NodeApproval, Name: "回滚确认"},
			{ID: "notify", Type: model.NodeApproval, Name: "上线确认"},
		},
		Edges: []model.EdgeSpec{
			{Source: "xor", Target: "notify", Default: true},
			{Source: "xor", Target: "rollback", RuleGroup: &model.ConditionGroup{Conditions: []model.Condition{
				{Field: "deploy.outcome", Operator: model.OpEqual, Value: "failure"},
			}}},
		},
	}
	plan := NewExecutionPlan(def)
	ids := func(nodes []model.NodeSpec) []string {
		return lo.Map(nodes, func(n model.NodeSpec, _ int) string { return n.ID })
	}

	testCases := []struct {
		name        string
		vars        model.Variables
		wantTargets []string
		wantSkipped []string
	}{
		{
			name:        "脚本输出命中条件分支，默认分支作为落选补齐段位",
			vars:        model.Variables{"deploy": map[string]any{"outcome": "failure"}},
			wantTargets: []string{"rollback"},
			wantSkipped: []string{"notify"},
		},
		{
			name:        "条件全部不命中时走默认分支而不是卡死",
			vars:        model.Variables{"deploy": map[string]any{"outcome": "success"}},
			wantTargets: []string{"notify"},
			wantSkipped: []string{"rollback"},
		},
		{
			name:        "缺少变量时同样走默认分支",
			vars:        model.Variables{},
			wantTargets: []string{"notify"},
			wantSkipped: []string{"rollback"},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := plan.CalculateTransition("xor", tc.vars)
			require.NoError(t, err)
			assert.Equal(t, tc.wantTargets, ids(res.Targets))
			assert.Equal(t, tc.wantSkipped, ids(res.SkippedTargets))
		})
	}
}
