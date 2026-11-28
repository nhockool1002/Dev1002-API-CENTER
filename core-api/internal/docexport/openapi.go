package docexport

import (
	"encoding/json"

	"gopkg.in/yaml.v3"
)

// OpenAPI dựng đặc tả OpenAPI 3.1 (YAML) cho 1 Endpoint, giúp sinh code client
// tự động trên Android (Retrofit/Ktor) và iOS (Alamofire/URLSession).
func OpenAPI(d EndpointDoc) []byte {
	return OpenAPIMulti(d.AppName, d.BaseURL, []EndpointDoc{d})
}

// OpenAPIMulti dựng 1 đặc tả OpenAPI gộp nhiều Endpoint (dùng cho "Export Toàn Bộ Workspace").
func OpenAPIMulti(appName, baseURL string, docs []EndpointDoc) []byte {
	paths := map[string]interface{}{}
	for _, d := range docs {
		pathItem, _ := paths[d.FullRoutePath()].(map[string]interface{})
		if pathItem == nil {
			pathItem = map[string]interface{}{}
		}
		pathItem[lowerMethod(d.HTTPMethod)] = buildOperation(d)
		paths[d.FullRoutePath()] = pathItem
	}

	doc := map[string]interface{}{
		"openapi": "3.1.0",
		"info": map[string]interface{}{
			"title":   appName + " API Documents",
			"version": "1.0.0",
		},
		"servers": []interface{}{map[string]interface{}{"url": baseURL}},
		"paths":   paths,
		"components": map[string]interface{}{
			"securitySchemes": map[string]interface{}{
				"AppSignature": map[string]interface{}{
					"type":        "apiKey",
					"in":          "header",
					"name":        "X-Signature",
					"description": "HMAC-SHA256 — xem Phần 3 tài liệu kèm theo (Canonical String 6 dòng).",
				},
			},
		},
	}
	out, _ := yaml.Marshal(doc)
	return out
}

func buildOperation(d EndpointDoc) map[string]interface{} {
	properties := map[string]interface{}{}
	required := []string{}
	for _, p := range d.Params {
		if p.In != "" && p.In != "body" {
			continue
		}
		prop := map[string]interface{}{"type": openAPIType(p.Type)}
		if p.Description != "" {
			prop["description"] = p.Description
		}
		if len(p.Enum) > 0 {
			prop["enum"] = p.Enum
		}
		if p.MinLength > 0 {
			prop["minLength"] = p.MinLength
		}
		if p.MaxLength > 0 {
			prop["maxLength"] = p.MaxLength
		}
		properties[p.Name] = prop
		if p.Required {
			required = append(required, p.Name)
		}
	}

	var successExample interface{}
	if len(d.SuccessSample) > 0 {
		_ = json.Unmarshal(d.SuccessSample, &successExample)
	}

	var successContent map[string]interface{}
	if d.RawResponse {
		successContent = map[string]interface{}{
			"application/octet-stream": map[string]interface{}{
				"schema": map[string]interface{}{"type": "string", "format": "binary"},
			},
		}
	} else {
		successContent = map[string]interface{}{
			"application/json": map[string]interface{}{
				"example": buildEnvelope(true, "SUCCESS", "Yêu cầu được xử lý thành công.", successExample),
			},
		}
	}
	responses := map[string]interface{}{
		"200": map[string]interface{}{
			"description": "Thành công",
			"content":     successContent,
		},
	}
	for _, e := range centralErrorCatalog {
		key := itoaStatus(e.HTTP)
		responses[key] = map[string]interface{}{
			"description": e.Message,
			"content": map[string]interface{}{
				"application/json": map[string]interface{}{
					"example": buildEnvelope(false, e.Code, e.Message, nil),
				},
			},
		}
	}

	var requestContent map[string]interface{}
	if d.RawBody {
		requestContent = map[string]interface{}{
			"application/octet-stream": map[string]interface{}{
				"schema": map[string]interface{}{"type": "string", "format": "binary"},
			},
		}
	} else {
		requestContent = map[string]interface{}{
			"application/json": map[string]interface{}{
				"schema": map[string]interface{}{
					"type":       "object",
					"properties": properties,
					"required":   required,
				},
			},
		}
	}
	requestBody := map[string]interface{}{
		"required": true,
		"content":  requestContent,
	}

	operation := map[string]interface{}{
		"summary":     d.EndpointCode + " — " + d.Description,
		"operationId": d.AppCode + "_" + d.EndpointCode,
		"tags":        []string{d.AppName},
		"parameters":  []interface{}{},
		"responses":   responses,
		"security":    []interface{}{map[string]interface{}{"AppSignature": []string{}}},
	}
	if d.HTTPMethod != "GET" && d.HTTPMethod != "DELETE" {
		operation["requestBody"] = requestBody
	}
	return operation
}

func openAPIType(t string) string {
	switch t {
	case "number", "boolean", "object":
		return t
	default:
		return "string"
	}
}

func lowerMethod(m string) string {
	switch m {
	case "GET":
		return "get"
	case "POST":
		return "post"
	case "PUT":
		return "put"
	case "DELETE":
		return "delete"
	case "PATCH":
		return "patch"
	default:
		return "post"
	}
}

func itoaStatus(n int) string {
	digits := []byte{}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	if len(digits) == 0 {
		return "0"
	}
	return string(digits)
}
