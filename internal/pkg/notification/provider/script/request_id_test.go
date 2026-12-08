package script

import (
	"testing"
	"time"

	"github.com/Duke1616/eflow/internal/pkg/notification"
	"github.com/stretchr/testify/assert"
)

func TestRequestIDIsDeterministic(t *testing.T) {
	base := time.Date(2026, 12, 8, 10, 5, 0, 0, time.UTC)
	msg := notification.Notification{Channel: notification.ChannelLarkCard, Receiver: "ou_1",
		Template: notification.Template{Title: "你提交的工单需要处理"}}
	other := msg
	other.Receiver = "ou_2"

	testCases := []struct {
		name     string
		a, b     notification.Notification
		at, bt   time.Time
		wantSame bool
	}{
		{name: "同一内容在窗口内重投得到相同标识", a: msg, b: msg, at: base, bt: base.Add(30 * time.Minute), wantSame: true},
		{name: "超过幂等窗口视为新通知", a: msg, b: msg, at: base, bt: base.Add(2 * time.Hour)},
		{name: "收件人不同是不同通知", a: msg, b: other, at: base, bt: base},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			a, b := RequestID(tc.a, tc.at), RequestID(tc.b, tc.bt)
			assert.Equal(t, tc.wantSame, a == b)
			assert.Contains(t, a, RequestIDPrefix)
		})
	}
}
