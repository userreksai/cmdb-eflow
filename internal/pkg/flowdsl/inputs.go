package flowdsl

import (
	"fmt"
	"strings"
)

// MaxInputFields 单个自动化节点可声明的入参字段上限
const MaxInputFields = 100

// SystemInputKeys 运行时注入的系统变量，不受入参白名单限制，始终传给脚本
var SystemInputKeys = []string{"ticket_id", "process_inst_id", "user_info"}

// HasInputAllowlist 是否配置了入参白名单
func (c AutoTaskConfig) HasInputAllowlist() bool {
	return len(c.InputFields) > 0
}

// SelectInputs 按入参白名单裁剪脚本入参：未配置白名单时原样返回；
// 配置后只保留白名单字段与系统变量，白名单中工单里不存在的字段不会凭空补出（脚本按缺省处理）
func (c AutoTaskConfig) SelectInputs(input map[string]any) map[string]any {
	if !c.HasInputAllowlist() {
		return input
	}
	selected := make(map[string]any, len(c.InputFields)+len(SystemInputKeys))
	for _, key := range SystemInputKeys {
		if v, ok := input[key]; ok {
			selected[key] = v
		}
	}
	for _, field := range c.InputFields {
		if v, ok := input[strings.TrimSpace(field)]; ok {
			selected[strings.TrimSpace(field)] = v
		}
	}
	return selected
}

// ValidateInputFields 发布时校验入参白名单：字段名非空、不重复、数量有上限
func (c AutoTaskConfig) ValidateInputFields() error {
	if len(c.InputFields) > MaxInputFields {
		return fmt.Errorf("传给脚本的字段不能超过 %d 个", MaxInputFields)
	}
	seen := make(map[string]struct{}, len(c.InputFields))
	for _, field := range c.InputFields {
		name := strings.TrimSpace(field)
		if name == "" {
			return fmt.Errorf("传给脚本的字段名不能为空")
		}
		if _, dup := seen[name]; dup {
			return fmt.Errorf("传给脚本的字段 %s 重复", name)
		}
		seen[name] = struct{}{}
	}
	return nil
}
