package flowdsl

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeAutoTaskExecutionPolicy(t *testing.T) {
	testCases := []struct {
		name          string
		raw           string
		wantKey       string
		wantRetry     int
		wantContinue  bool
		wantPolicyErr bool
	}{
		{
			name:         "解析输出键、重试次数与失败策略",
			raw:          `{"codebook_id":1,"runner_id":2,"output_key":"build","retry_max":2,"on_failure":"continue"}`,
			wantKey:      "build",
			wantRetry:    2,
			wantContinue: true,
		},
		{
			name:    "未配置时输出键使用节点 ID 并替换非法字符",
			raw:     `{"codebook_id":1,"runner_id":2}`,
			wantKey: "auto_1",
		},
		{
			name:          "重试次数超限校验失败",
			raw:           `{"codebook_id":1,"runner_id":2,"retry_max":9}`,
			wantKey:       "auto_1",
			wantRetry:     9,
			wantPolicyErr: true,
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			node := &Node{ID: "auto-1", Type: NodeAutoTask}
			decodeNodePayload([]byte(tc.raw), node)
			cfg, ok := node.AsAutoTask()
			require.True(t, ok)
			assert.Equal(t, tc.wantKey, cfg.ResolveOutputKey(node.ID))
			assert.Equal(t, tc.wantRetry, cfg.RetryMax)
			assert.Equal(t, tc.wantContinue, cfg.ContinueOnFailure())
			assert.Equal(t, tc.wantPolicyErr, cfg.ValidateExecutionPolicy() != nil)
		})
	}
}

func TestDecodeAutoTaskInputFields(t *testing.T) {
	node := &Node{ID: "auto-1", Type: NodeAutoTask}
	decodeNodePayload([]byte(`{"codebook_id":1,"runner_id":2,"input_fields":["env","app"]}`), node)
	cfg, ok := node.AsAutoTask()
	require.True(t, ok)
	assert.Equal(t, []string{"env", "app"}, cfg.InputFields)
	assert.True(t, cfg.HasInputAllowlist())
}
