package ticket

import (
	"context"
	"testing"

	"github.com/Duke1616/eflow/internal/domain"
	"github.com/Duke1616/eflow/internal/errs"
	"github.com/Duke1616/eflow/internal/event"
	"github.com/Duke1616/eflow/internal/repository"
	repomocks "github.com/Duke1616/eflow/internal/repository/mocks"
	enginemocks "github.com/Duke1616/eflow/internal/service/engine/mocks"
	templateSvc "github.com/Duke1616/eflow/internal/service/template"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type fakeTemplates struct {
	templateSvc.Service
	tpl domain.Template
}

func (f fakeTemplates) DetailTemplate(context.Context, int64) (domain.Template, error) {
	return f.tpl, nil
}

type fakeProducer struct{ events []event.TicketEvent }

func (p *fakeProducer) Produce(_ context.Context, evt event.TicketEvent) error {
	p.events = append(p.events, evt)
	return nil
}

func TestCreateTicketGuards(t *testing.T) {
	rules := []domain.Rule{
		{"type": "input", "field": "host", "title": "主机", "$required": true},
		{"type": "select", "field": "env", "title": "环境", "options": []any{
			map[string]any{"label": "测试", "value": "test"}, map[string]any{"label": "生产", "value": "prod"}}},
	}
	tpl := domain.Template{Id: 1, Name: "发布", WorkflowId: 10, Rules: rules}

	testCases := []struct {
		name       string
		req        domain.Ticket
		repoErr    error
		wantReason string
		wantErr    error
		wantData   map[string]any
		wantEvent  bool
	}{
		{name: "篡改 workflow_id 被拒绝",
			req:        domain.Ticket{TemplateId: 1, WorkflowId: 99, CreateBy: "alice", Provide: domain.SYSTEM, Status: domain.START, Data: map[string]any{"host": "h1"}},
			wantReason: "TEMPLATE_WORKFLOW_MISMATCH"},
		{name: "缺少必填字段",
			req:     domain.Ticket{TemplateId: 1, WorkflowId: 10, CreateBy: "alice", Provide: domain.SYSTEM, Status: domain.START, Data: map[string]any{}},
			wantErr: ValidationError},
		{name: "选择值不在可选范围",
			req:     domain.Ticket{TemplateId: 1, WorkflowId: 10, CreateBy: "alice", Provide: domain.SYSTEM, Status: domain.START, Data: map[string]any{"host": "h1", "env": "dev"}},
			wantErr: ValidationError},
		{name: "只保留模板声明的字段，系统变量被剔除",
			req: domain.Ticket{TemplateId: 1, WorkflowId: 10, CreateBy: "alice", Provide: domain.SYSTEM, Status: domain.START,
				Data: map[string]any{"host": "h1", "env": "prod", "starter": "admin", "evil": "x"}},
			wantData: map[string]any{"host": "h1", "env": "prod"}, wantEvent: true},
		{name: "幂等键重复视为成功且不重复启动流程",
			req: domain.Ticket{TemplateId: 1, WorkflowId: 10, CreateBy: "alice", Provide: domain.SYSTEM, Status: domain.START, IdempotencyKey: "k1",
				Data: map[string]any{"host": "h1"}},
			repoErr: repository.ErrTicketDuplicated, wantData: map[string]any{"host": "h1"}},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			repo := repomocks.NewMockTicketRepository(ctrl)
			var saved domain.Ticket
			if tc.wantData != nil {
				repo.EXPECT().CreateTicket(gomock.Any(), gomock.Any()).DoAndReturn(
					func(_ context.Context, req domain.Ticket) (int64, error) {
						saved = req
						return 7, tc.repoErr
					})
			}
			producer := &fakeProducer{}
			svc := NewService(repo, fakeTemplates{tpl: tpl}, nil, nil, producer)

			err := svc.CreateTicket(context.Background(), tc.req)
			switch {
			case tc.wantReason != "":
				require.Error(t, err)
				assert.True(t, errs.IsReason(err, tc.wantReason))
				return
			case tc.wantErr != nil:
				require.ErrorIs(t, err, tc.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.wantData, map[string]any(saved.Data))
			assert.Equal(t, int64(10), saved.WorkflowId)
			assert.Equal(t, tc.wantEvent, len(producer.events) == 1)
		})
	}
}

func TestSanitizeTicketDataConditionalAndPattern(t *testing.T) {
	rules := []domain.Rule{
		{"type": "radio", "field": "mode", "title": "模式", "options": []any{
			map[string]any{"value": "auto"}, map[string]any{"value": "manual"}},
			"control": []any{map[string]any{"value": "manual", "rule": []any{
				map[string]any{"type": "input", "field": "reason", "title": "原因", "$required": true},
			}}}},
		{"type": "input", "field": "version", "title": "版本", "validate": []any{
			map[string]any{"pattern": `^\d+\.\d+\.\d+$`}}},
		{"type": "row", "children": []any{map[string]any{"type": "input", "field": "nested", "title": "嵌套"}}},
	}
	out, err := sanitizeTicketData(rules, map[string]any{"mode": "auto", "version": "1.2.3", "nested": "n"})
	require.NoError(t, err, "联动隐藏的必填字段不强制")
	assert.Equal(t, "n", out["nested"], "布局容器内的字段也被识别")

	_, err = sanitizeTicketData(rules, map[string]any{"mode": "auto", "version": "v1"})
	require.ErrorIs(t, err, ValidationError)
}

// TestPassRejectsTaskOfAnotherTicket 用自己的任务 ID 配合他人的工单 ID 审批时必须被拒绝，避免把字段写进别人的工单
func TestPassRejectsTaskOfAnotherTicket(t *testing.T) {
	ctrl := gomock.NewController(t)
	repo := repomocks.NewMockTicketRepository(ctrl)
	repo.EXPECT().Detail(gomock.Any(), int64(2002)).Return(domain.Ticket{
		Id: 2002, WorkflowId: 10,
		Process: domain.Process{EngineType: domain.EngineTypeFlowx, InstanceID: domain.NewID("inst_victim")},
	}, nil)
	engine := enginemocks.NewMockIEngine(ctrl)
	engine.EXPECT().GetTaskContext(gomock.Any(), domain.EngineTypeFlowx, domain.NewID("task_mine")).Return(domain.TaskContext{
		EngineType: domain.EngineTypeFlowx, TaskID: domain.NewID("task_mine"),
		ProcessInstanceID: domain.NewID("inst_mine"), Assignee: "bob",
	}, nil)
	svc := NewService(repo, nil, engine, nil, nil)

	err := svc.Pass(context.Background(), 2002, "task_mine", "bob", false, "", map[string]any{"host": "evil"})
	require.Error(t, err)
	assert.True(t, errs.IsReason(err, "TASK_TICKET_MISMATCH"))
}
