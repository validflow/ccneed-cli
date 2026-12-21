package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/validflow/ccneed-cli/internal/version"
)

const maxUpgradeBodyBytes = 8 * 1024

// UpgradeInfo 保存服务端 426 返回的非敏感版本要求，不回显原始响应文本。
type UpgradeInfo struct {
	CurrentVersion string `json:"current_version,omitempty"`
	MinVersion     string `json:"min_version,omitempty"`
	LatestVersion  string `json:"latest_version,omitempty"`
	Command        string `json:"command"`
}

// Error 是可公开的传输错误；原因保留用于 errors.Is，不用于终端原样输出。
type Error struct {
	Code    string       `json:"code"`
	Status  int          `json:"http_status,omitempty"`
	Upgrade *UpgradeInfo `json:"-"`
	cause   error
}

// Error 返回不包含地址、凭证或服务响应内容的短说明。
//
// Returns:
//
//	安全的错误摘要。
func (e *Error) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("API request failed (%s, HTTP %d)", e.Code, e.Status)
	}
	return "API request failed (" + e.Code + ")"
}

// Unwrap 保留超时和取消原因，方便上层判断恢复操作。
//
// Returns:
//
//	内部错误；没有原因时为 nil。
//
// Errors:
//
//	仅暴露错误链，不执行副作用。
func (e *Error) Unwrap() error { return e.cause }

var httpStatusCodes = map[int]string{
	401: "unauthorized",
	402: "insufficient_credits",
	403: "forbidden",
	404: "not_found",
	409: "conflict",
	422: "invalid_input",
	426: "upgrade_required",
	429: "rate_limited",
}

// statusCode 将 HTTP 状态映射为稳定的机器错误码。
//
// Args:
//
//	status: HTTP 响应状态。
//
// Returns:
//
//	不依赖服务文案的错误码。
func statusCode(status int) string {
	if code, ok := httpStatusCodes[status]; ok {
		return code
	}
	if status >= 300 && status < 400 {
		return "redirect_refused"
	}
	if status >= 500 {
		return "server_error"
	}
	return "request_failed"
}

// parseUpgradeInfo 仅提取通过稳定 SemVer 校验的最低版与最新版，不回显任意服务端文本。
//
// Args:
//
//	response: 服务端返回的 426 HTTP 响应。
//	currentVersion: 当前 CLI 构建版本。
//
// Returns:
//
//	结构化的安全升级提示。
func parseUpgradeInfo(response *http.Response, currentVersion string) *UpgradeInfo {
	minVersion := version.Normalize(response.Header.Get("X-CCNeed-CLI-Min"))
	latestVersion := version.Normalize(response.Header.Get("X-CCNeed-CLI-Latest"))
	if response.Body != nil {
		var payload struct {
			MinVersion    string `json:"min_version"`
			LatestVersion string `json:"latest_version"`
		}
		if data, err := io.ReadAll(io.LimitReader(response.Body, maxUpgradeBodyBytes)); err == nil {
			if json.Unmarshal(data, &payload) == nil {
				if candidate := version.Normalize(payload.MinVersion); candidate != "" {
					minVersion = candidate
				}
				if candidate := version.Normalize(payload.LatestVersion); candidate != "" {
					latestVersion = candidate
				}
			}
		}
	}
	return &UpgradeInfo{
		CurrentVersion: version.Normalize(currentVersion),
		MinVersion:     minVersion,
		LatestVersion:  latestVersion,
		Command:        "ccneed update",
	}
}
