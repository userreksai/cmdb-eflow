package flowx

import (
	"testing"

	"github.com/Duke1616/eflow/internal/pkg/flowdsl"
	"github.com/stretchr/testify/require"
)

func autoNode(id string, props map[string]any) map[string]any {
	base := map[string]any{"name": id, "codebook_id": 1, "runner_id": 2}
	for k, v := range props {
		base[k] = v
	}
	return map[string]any{"id": id, "type": "automation", "properties": base}
}

func TestAutomationPublishValidation(t *testing.T) {
	testCases := []struct {
		name    string
		nodes   []any
		edges   []any
		wantErr string
	}{
		{name: "配置完整可以发布", nodes: []any{autoNode("build", nil)}},
		{name: "未选择脚本", nodes: []any{autoNode("build", map[string]any{"codebook_id": 0})}, wantErr: "未选择脚本"},
		{name: "未选择默认执行单元", nodes: []any{autoNode("build", map[string]any{"runner_id": 0})}, wantErr: "默认执行单元"},
		{name: "补偿节点指向自己", nodes: []any{autoNode("build", map[string]any{"compensation_node_id": "build"})},
			wantErr: "不能将自身配置为补偿节点"},
		{name: "补偿节点不存在", nodes: []any{autoNode("build", map[string]any{"compensation_node_id": "ghost"})},
			wantErr: "不存在或不是自动化节点"},
		{name: "重试次数超限", nodes: []any{autoNode("build", map[string]any{"retry_max": 9})}, wantErr: "自动重试次数"},
		{name: "失败策略非法", nodes: []any{autoNode("build", map[string]any{"on_failure": "ignore"})}, wantErr: "失败策略"},
		{name: "输出变量名与系统变量冲突", nodes: []any{autoNode("build", map[string]any{"output_key": "ticket_id"})},
			wantErr: "系统变量冲突"},
		{name: "输出变量名重复", nodes: []any{
			autoNode("a", map[string]any{"output_key": "out"}), autoNode("b", map[string]any{"output_key": "out"}),
		}, wantErr: "重复"},
		{name: "延迟执行超过一年", nodes: []any{autoNode("build", map[string]any{"schedule": map[string]any{
			"type": "delay", "unit": "day", "source": map[string]any{"type": "fixed", "value": 400},
		}})}, wantErr: "365 天"},
		{name: "同一网关多条默认分支", nodes: []any{
			map[string]any{"id": "gw", "type": "gateway", "properties": map[string]any{"name": "分流"}},
			autoNode("a", nil), autoNode("b", nil),
		}, edges: []any{
			map[string]any{"id": "e1", "sourceNodeId": "gw", "targetNodeId": "a", "properties": map[string]any{"is_default": true}},
			map[string]any{"id": "e2", "sourceNodeId": "gw", "targetNodeId": "b", "properties": map[string]any{"is_default": true}},
		}, wantErr: "多条默认分支"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			nodes := append([]any{map[string]any{"id": "start", "type": "start", "properties": map[string]any{"name": "开始"}}},
				tc.nodes...)
			nodes = append(nodes, map[string]any{"id": "end", "type": "end", "properties": map[string]any{"name": "结束"}})
			edges := tc.edges
			if edges == nil {
				prev := "start"
				for i, n := range tc.nodes {
					id := n.(map[string]any)["id"].(string)
					edges = append(edges, map[string]any{"id": "s" + id, "sourceNodeId": prev, "targetNodeId": id})
					prev = id
					if i == len(tc.nodes)-1 {
						edges = append(edges, map[string]any{"id": "e" + id, "sourceNodeId": id, "targetNodeId": "end"})
					}
				}
			}
			graph, err := flowdsl.Parse(map[string]any{"nodes": nodes, "edges": edges})
			require.NoError(t, err)

			_, err = NewConverter().Convert("proc", "发布校验", graph)

			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
		})
	}
}
