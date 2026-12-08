package ticket

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/Duke1616/eflow/internal/domain"
)

// templateFormField 从模板表单规则（form-create JSON）中提取的、需要服务端校验的字段定义。
type templateFormField struct {
	field       string
	title       string
	required    bool
	conditional bool // 由联动（control）控制显隐的字段：可能被隐藏，不做必填校验
	patterns    []string
	options     []any // 选择类控件的可选值；为空表示不限制
	multiple    bool
}

// optionControlTypes 取值必须落在 options 中的控件类型
var optionControlTypes = map[string]bool{"select": true, "radio": true, "checkbox": true, "elSelect": true, "elRadio": true, "elCheckbox": true}

// multipleControlTypes 取值为数组的控件类型
var multipleControlTypes = map[string]bool{"checkbox": true, "elCheckbox": true}

// collectTemplateFields 递归遍历模板规则，收集所有声明了 field 的控件。
//
// 为什么在服务端再校验一次：前端校验可以被篡改请求绕过，而工单数据会成为流程变量、
// 自动化脚本入参与执行单元路由的判断依据，必须以模板定义为准。
func collectTemplateFields(rules []domain.Rule) []templateFormField {
	var out []templateFormField
	var walk func(items []any, conditional bool)
	walkRule := func(rule map[string]any, conditional bool) {
		if field, _ := rule["field"].(string); strings.TrimSpace(field) != "" {
			typ, _ := rule["type"].(string)
			f := templateFormField{
				field:       field,
				title:       firstString(rule["title"], field),
				conditional: conditional || isHiddenRule(rule),
				required:    isTruthy(rule["$required"]),
			}
			if validates, ok := rule["validate"].([]any); ok {
				for _, v := range validates {
					vm, _ := v.(map[string]any)
					if vm == nil {
						continue
					}
					if isTruthy(vm["required"]) {
						f.required = true
					}
					if p, _ := vm["pattern"].(string); p != "" {
						f.patterns = append(f.patterns, p)
					}
				}
			}
			if optionControlTypes[typ] {
				f.options = optionValues(rule["options"])
				props, _ := rule["props"].(map[string]any)
				f.multiple = multipleControlTypes[typ] || isTruthy(props["multiple"])
			}
			out = append(out, f)
		}
		if children, ok := rule["children"].([]any); ok {
			walk(children, conditional)
		}
		if controls, ok := rule["control"].([]any); ok {
			for _, c := range controls {
				if cm, _ := c.(map[string]any); cm != nil {
					if sub, ok := cm["rule"].([]any); ok {
						walk(sub, true)
					}
				}
			}
		}
	}
	walk = func(items []any, conditional bool) {
		for _, item := range items {
			if rule, ok := item.(map[string]any); ok {
				walkRule(rule, conditional)
			}
		}
	}
	for _, r := range rules {
		walkRule(r, false)
	}
	return out
}

// sanitizeTicketData 按模板定义校验并过滤提单数据：
//   - 只保留模板声明的字段（白名单），防止伪造 starter、ticket_id 等系统变量或注入未声明的脚本入参；
//   - 必填、正则、可选值范围按模板规则校验。
//
// 模板没有任何字段定义时（历史模板或纯说明模板）保持原数据，只剔除系统保留变量。
func sanitizeTicketData(rules []domain.Rule, data map[string]any) (map[string]any, error) {
	fields := collectTemplateFields(rules)
	if len(fields) == 0 {
		out := make(map[string]any, len(data))
		for k, v := range data {
			if !domain.IsSystemVariable(k) {
				out[k] = v
			}
		}
		return out, nil
	}

	out := make(map[string]any, len(fields))
	for _, f := range fields {
		if domain.IsSystemVariable(f.field) {
			continue
		}
		val, exists := data[f.field]
		if isEmptyValue(val) {
			if f.required && !f.conditional {
				return nil, fmt.Errorf("%w: [%s] 为必填项", ValidationError, f.title)
			}
			if exists {
				out[f.field] = val
			}
			continue
		}
		for _, p := range f.patterns {
			re, err := regexp.Compile(p)
			if err != nil {
				continue // 模板里的正则无效时不阻塞提单，与前端行为保持一致
			}
			if s, ok := val.(string); ok && !re.MatchString(s) {
				return nil, fmt.Errorf("%w: [%s] 格式不正确", ValidationError, f.title)
			}
		}
		if len(f.options) > 0 {
			if err := checkOptions(f, val); err != nil {
				return nil, err
			}
		}
		out[f.field] = val
	}
	return out, nil
}

func checkOptions(f templateFormField, val any) error {
	values := []any{val}
	if arr, ok := val.([]any); ok {
		if !f.multiple {
			return fmt.Errorf("%w: [%s] 只能选择一个值", ValidationError, f.title)
		}
		values = arr
	}
	for _, v := range values {
		if !containsOption(f.options, v) {
			return fmt.Errorf("%w: [%s] 的值 %v 不在可选范围内", ValidationError, f.title, v)
		}
	}
	return nil
}

func containsOption(options []any, v any) bool {
	for _, o := range options {
		if reflect.DeepEqual(o, v) || fmt.Sprint(o) == fmt.Sprint(v) {
			return true
		}
	}
	return false
}

func optionValues(raw any) []any {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			if v, exists := m["value"]; exists {
				out = append(out, v)
			}
		}
	}
	return out
}

func isHiddenRule(rule map[string]any) bool {
	if isTruthy(rule["hidden"]) {
		return true
	}
	if d, ok := rule["display"].(bool); ok && !d {
		return true
	}
	return false
}

func isTruthy(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case string:
		return strings.TrimSpace(t) != ""
	default:
		return false
	}
}

func isEmptyValue(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(t) == ""
	case []any:
		return len(t) == 0
	case map[string]any:
		return len(t) == 0
	default:
		return false
	}
}

func firstString(v any, fallback string) string {
	if s, ok := v.(string); ok && s != "" {
		return s
	}
	return fallback
}
