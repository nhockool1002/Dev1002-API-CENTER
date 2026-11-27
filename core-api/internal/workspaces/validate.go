package workspaces

import (
	"fmt"

	"dev1002-api-center/core-api/internal/response"
)

// ValidateBody kiểm tra body JSON đã parse (map[string]interface{}) theo RequestSchema
// khai báo cho endpoint (Phần 4). Chỉ áp dụng cho tham số "in": "body".
func ValidateBody(schema []ParamSpec, body map[string]interface{}) []response.FieldError {
	var errs []response.FieldError
	for _, p := range schema {
		if p.In != "" && p.In != "body" {
			continue
		}
		raw, present := body[p.Name]
		if !present || raw == nil || raw == "" {
			if p.Required {
				errs = append(errs, response.FieldError{Field: p.Name, Reason: "Trường này là bắt buộc."})
			}
			continue
		}
		if err := checkType(p, raw); err != "" {
			errs = append(errs, response.FieldError{Field: p.Name, Reason: err})
		}
	}
	return errs
}

func checkType(p ParamSpec, raw interface{}) string {
	switch p.Type {
	case "string":
		s, ok := raw.(string)
		if !ok {
			return "Giá trị phải là kiểu chuỗi (string)."
		}
		if p.MinLength > 0 && len(s) < p.MinLength {
			return fmt.Sprintf("Độ dài tối thiểu %d ký tự.", p.MinLength)
		}
		if p.MaxLength > 0 && len(s) > p.MaxLength {
			return fmt.Sprintf("Độ dài tối đa %d ký tự.", p.MaxLength)
		}
		if len(p.Enum) > 0 && !contains(p.Enum, s) {
			return fmt.Sprintf("Giá trị phải thuộc: %v.", p.Enum)
		}
	case "number":
		if _, ok := raw.(float64); !ok {
			return "Giá trị phải là kiểu số (number)."
		}
	case "boolean":
		if _, ok := raw.(bool); !ok {
			return "Giá trị phải là kiểu boolean."
		}
	case "object":
		if _, ok := raw.(map[string]interface{}); !ok {
			return "Giá trị phải là kiểu object (JSON)."
		}
	}
	return ""
}

func contains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}
