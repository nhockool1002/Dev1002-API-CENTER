package docexport

import (
	"encoding/json"

	"dev1002-api-center/core-api/internal/workspaces"
)

// Postman dựng Postman Collection v2.1 kèm Pre-request Script tự động tính
// X-Timestamp, X-Nonce, băm SHA-256 body và ký HMAC-SHA256 mỗi khi nhấn Send.
func Postman(d EndpointDoc) []byte {
	return PostmanMulti(d.AppName, d.BaseURL, []EndpointDoc{d})
}

// PostmanMulti dựng 1 Collection gồm nhiều Endpoint — dùng cho nút "Export Toàn Bộ Workspace".
func PostmanMulti(appName, baseURL string, docs []EndpointDoc) []byte {
	items := make([]interface{}, 0, len(docs))
	var sharedSecretPlaceholder string
	for _, d := range docs {
		items = append(items, postmanItem(d))
		sharedSecretPlaceholder = d.AppSecretDisplay
	}
	collection := map[string]interface{}{
		"info": map[string]interface{}{
			"name":   appName + " — API Documents",
			"schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json",
		},
		"variable": []map[string]interface{}{
			{"key": "base_url", "value": baseURL},
			{"key": "app_secret", "value": sharedSecretPlaceholder},
		},
		"item": items,
	}
	out, _ := json.MarshalIndent(collection, "", "  ")
	return out
}

func postmanItem(d EndpointDoc) map[string]interface{} {
	preRequestScript := []string{
		"// Tự động sinh bởi dev1002-api-center — Export API Documents",
		"const CryptoJS = require('crypto-js');",
		"const appSecret = pm.collectionVariables.get('app_secret') || '" + d.AppSecretDisplay + "';",
		"const timestamp = Math.floor(Date.now() / 1000).toString();",
		"const nonce = require('uuid').v4();",
		"const method = pm.request.method;",
		"const url = pm.request.url.toString().split('?')[0];",
		"const path = '/' + url.split('/').slice(3).join('/');",
		"let query = pm.request.url.query.all().map(q => `${q.key}=${encodeURIComponent(q.value)}`).sort().join('&');",
		"const rawBody = pm.request.body && pm.request.body.raw ? pm.request.body.raw : '';",
		"const bodyHash = CryptoJS.SHA256(rawBody).toString(CryptoJS.enc.Hex);",
		"const canonical = [method, path, query, timestamp, nonce, bodyHash].join('\\n');",
		"const signature = CryptoJS.HmacSHA256(canonical, appSecret).toString(CryptoJS.enc.Hex);",
		"pm.request.headers.upsert({ key: 'X-Timestamp', value: timestamp });",
		"pm.request.headers.upsert({ key: 'X-Nonce', value: nonce });",
		"pm.request.headers.upsert({ key: 'X-Signature', value: signature });",
	}

	headers := []map[string]interface{}{
		{"key": "Content-Type", "value": "application/json"},
		{"key": "X-App-ID", "value": d.AppID},
		{"key": "X-Platform", "value": "android"},
		{"key": "X-App-Version", "value": "1.0.0"},
	}
	if d.AuthLevel == "APP_SIGN_USER_JWT" {
		headers = append(headers, map[string]interface{}{"key": "Authorization", "value": "Bearer {{user_access_token}}"})
	}

	bodyRaw := "{}"
	if sample := paramsToSampleBody(d.Params); len(sample) > 0 {
		if b, mErr := json.MarshalIndent(sample, "", "  "); mErr == nil {
			bodyRaw = string(b)
		}
	}

	return map[string]interface{}{
		"name": d.EndpointCode + " — " + d.Description,
		"event": []map[string]interface{}{
			{"listen": "prerequest", "script": map[string]interface{}{"type": "text/javascript", "exec": preRequestScript}},
		},
		"request": map[string]interface{}{
			"method": d.HTTPMethod,
			"header": headers,
			"body":   map[string]interface{}{"mode": "raw", "raw": bodyRaw, "options": map[string]interface{}{"raw": map[string]string{"language": "json"}}},
			"url": map[string]interface{}{
				"raw":  d.FullURL(),
				"host": []string{"{{base_url}}"},
				"path": splitPath(d.FullRoutePath()),
			},
		},
	}
}

func splitPath(p string) []string {
	var parts []string
	cur := ""
	for _, ch := range p {
		if ch == '/' {
			if cur != "" {
				parts = append(parts, cur)
				cur = ""
			}
			continue
		}
		cur += string(ch)
	}
	if cur != "" {
		parts = append(parts, cur)
	}
	return parts
}

func paramsToSampleBody(params []workspaces.ParamSpec) map[string]interface{} {
	sample := map[string]interface{}{}
	for _, p := range params {
		if p.In != "" && p.In != "body" {
			continue
		}
		switch p.Type {
		case "number":
			sample[p.Name] = 0
		case "boolean":
			sample[p.Name] = false
		case "object":
			sample[p.Name] = map[string]interface{}{}
		default:
			if len(p.Enum) > 0 {
				sample[p.Name] = p.Enum[0]
			} else {
				sample[p.Name] = ""
			}
		}
	}
	return sample
}
