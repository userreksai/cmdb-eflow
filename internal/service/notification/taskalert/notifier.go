// Package taskalert 自动化节点需要人工介入（重试用尽、阻塞、无可用分支）时通知工单发起人。
//
// 与 CI/CD 平台的"构建失败通知"一致：失败不能只停在任务列表里等人发现，
// 必须主动告知责任人。通知走统一的 sender（脚本模式下由通知脚本投递），尽力而为，失败只记日志。
package taskalert

import (
	"context"
	"fmt"
	"time"

	userv1 "github.com/Duke1616/eflow/api/proto/gen/eiam/user/v1"
	"github.com/Duke1616/eflow/internal/domain"
	"github.com/Duke1616/eflow/internal/pkg/notification"
	"github.com/Duke1616/eflow/internal/pkg/notification/sender"
	"github.com/Duke1616/eflow/internal/service/ticket"
	"github.com/Duke1616/eflow/internal/service/workflow"
	"github.com/gotomicro/ego/core/elog"
	"github.com/samber/lo"
)

// sendTimeout 通知是辅助能力，不能拖慢任务状态机
const sendTimeout = 10 * time.Second

// wechatNotifyMethod 流程通知渠道配置中企业微信的取值（1 为飞书）
const wechatNotifyMethod = 2

// Notifier 自动化节点异常通知
type Notifier struct {
	sender    sender.NotificationSender
	tickets   ticket.Service
	workflows workflow.Service
	users     userv1.UserServiceClient
	logger    *elog.Component
}

// NewNotifier 创建自动化节点异常通知器
func NewNotifier(sender sender.NotificationSender, tickets ticket.Service, workflows workflow.Service,
	users userv1.UserServiceClient) *Notifier {
	return &Notifier{
		sender: sender, tickets: tickets, workflows: workflows, users: users,
		logger: elog.DefaultLogger.With(elog.FieldComponentName("notification.taskalert")),
	}
}

// NotifyTaskAttention 通知发起人：自动化节点停在需要人工处理的状态
func (n *Notifier) NotifyTaskAttention(ctx context.Context, task domain.Task, reason string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendTimeout)
	defer cancel()
	if err := n.notify(ctx, task, reason); err != nil {
		n.logger.Warn("发送自动化节点异常通知失败", elog.Int64("taskID", task.ID), elog.FieldErr(err))
	}
}

func (n *Notifier) notify(ctx context.Context, task domain.Task, reason string) error {
	t, err := n.tickets.GetByID(ctx, task.TicketID)
	if err != nil {
		return fmt.Errorf("查询工单失败: %w", err)
	}
	wf, err := n.workflows.Find(ctx, t.WorkflowId)
	if err != nil {
		return fmt.Errorf("查询流程失败: %w", err)
	}
	if !wf.IsNotify || t.CreateBy == "" {
		return nil
	}
	channel := lo.Ternary(wf.NotifyMethod == wechatNotifyMethod, notification.ChannelWechat, notification.ChannelLarkCard)
	receiver := n.resolveReceiver(ctx, t.CreateBy, channel)
	if receiver == "" {
		return nil
	}
	_, err = n.sender.Send(ctx, BuildNotification(task, t, wf, channel, receiver, reason))
	return err
}

// BuildNotification 组装异常通知内容
func BuildNotification(task domain.Task, t domain.Ticket, wf domain.Workflow, channel notification.Channel,
	receiver, reason string) notification.Notification {
	nodeName := lo.Ternary(task.NodeName != "", task.NodeName, task.NodeID)
	return notification.Notification{
		Channel:    channel,
		Receiver:   receiver,
		WorkFlowID: wf.Id,
		Template: notification.Template{
			Name:  domain.NotifyTypeApproval,
			Title: fmt.Sprintf("你提交的工单【%s】自动化节点需要处理", wf.Name),
			Fields: []notification.Field{
				{IsShort: true, Tag: "lark_md", Content: fmt.Sprintf("**工单编号:**\n%d", t.Id)},
				{IsShort: true, Tag: "lark_md", Content: fmt.Sprintf("**节点:**\n%s", nodeName)},
				{IsShort: true, Tag: "lark_md", Content: fmt.Sprintf("**轮次:**\n%d", task.Round)},
				{IsShort: false, Tag: "lark_md", Content: fmt.Sprintf("**原因:**\n%s", reason)},
			},
			HideForm: true,
			Remark:   "可在工单详情的自动化任务中查看日志，修正后重试或跳过",
		},
	}
}

func (n *Notifier) resolveReceiver(ctx context.Context, username string, channel notification.Channel) string {
	if n.users == nil {
		return username
	}
	resp, err := n.users.QueryByUsernames(ctx, &userv1.QueryByUsernamesReq{Usernames: []string{username}})
	if err != nil || resp == nil || len(resp.GetUsers()) == 0 {
		// 查不到用户时以账号兜底：脚本模式下通知脚本可自行按账号解析收件人
		return username
	}
	u := resp.GetUsers()[0]
	id := lo.Ternary(channel == notification.ChannelWechat, u.GetWechatUserId(), u.GetLarkUserId())
	return lo.Ternary(id != "", id, username)
}
