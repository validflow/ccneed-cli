package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/validflow/ccneed-cli/internal/version"
)

const requestTimeout = 30 * time.Second
const maxJSONBytes = 4 * 1024 * 1024

// Client 将每个请求和凭证绑定到一个明确选择的服务 origin。
type Client struct {
	origin        *url.URL
	token         string
	http          *http.Client
	clientVersion string
	onRelease     func(origin, latest, minimum string)
}

// WithClientVersion 绑定当前稳定构建版本，供请求头和 426 升级提示使用。
//
// Args:
//
//	current: 当前 CLI 构建版本，非稳定值不发送。
//
// Returns:
//
//	当前客户端实例，便于链式配置。
func (c *Client) WithClientVersion(current string) *Client {
	if c != nil {
		c.clientVersion = version.Normalize(current)
	}
	return c
}

// WithReleaseObserver 注册响应头版本回调，仅传递已校验的公开稳定版本。
//
// Args:
//
//	observer: 接收 origin、最新版本和最低兼容版本的回调函数。
//
// Returns:
//
//	当前客户端实例，便于链式配置。
func (c *Client) WithReleaseObserver(observer func(origin, latest, minimum string)) *Client {
	if c != nil {
		c.onRelease = observer
	}
	return c
}

// attachClientVersion 在已配置的稳定版本存在时附加 X-CCNeed-CLI-Version 请求头。
//
// Args:
//
//	request: 待发出的同源 HTTP 请求。
func (c *Client) attachClientVersion(request *http.Request) {
	if c != nil && c.clientVersion != "" {
		request.Header.Set("X-CCNeed-CLI-Version", c.clientVersion)
	}
}

// observeResponse 提取服务端附带的公开版本响应头并通知观察者。
//
// Args:
//
//	response: 本次同源 HTTP 响应。
func (c *Client) observeResponse(response *http.Response) {
	if c == nil || c.onRelease == nil || response == nil {
		return
	}
	latest := version.Normalize(response.Header.Get("X-CCNeed-CLI-Latest"))
	minimum := version.Normalize(response.Header.Get("X-CCNeed-CLI-Min"))
	if latest != "" || minimum != "" {
		c.onRelease(c.Origin(), latest, minimum)
	}
}

// statusError 将非 2xx 响应转换为安全的机器错误，并为 426 附加受控升级信息。
//
// Args:
//
//	response: 非 2xx HTTP 响应。
//
// Returns:
//
//	脱敏后的 API 错误。
func (c *Client) statusError(response *http.Response) *Error {
	err := &Error{Code: statusCode(response.StatusCode), Status: response.StatusCode}
	if response.StatusCode == http.StatusUpgradeRequired {
		err.Upgrade = parseUpgradeInfo(response, c.clientVersion)
	}
	return err
}

// New 创建不跟随重定向、不自动重试的 API 客户端。
//
// Args:
//
//	origin: 已被用户或配置明确选择的服务 origin。
//	token: 该 origin 的凭证；空值用于尚未认证的请求。
//	transport: 可注入 HTTP 传输；nil 使用标准传输。
//
// Returns:
//
//	origin 绑定的客户端，或配置错误。
//
// Errors:
//
//	返回不合法的 origin 或凭证格式错误，不回显输入值。
func New(origin, token string, transport http.RoundTripper) (*Client, error) {
	return newClient(origin, token, transport, false)
}

// NewWithInsecureHTTP creates a client for an explicitly selected HTTP staging origin.
//
// Args:
//
//	origin: Explicit HTTP(S) service origin.
//	token: Credential bound to that exact origin, or empty before login.
//	transport: Optional HTTP transport.
//
// Returns:
//
//	Origin-bound client, or a configuration error.
//
// Errors:
//
//	Rejects malformed origins and invalid token characters.
func NewWithInsecureHTTP(origin, token string, transport http.RoundTripper) (*Client, error) {
	return newClient(origin, token, transport, true)
}

// newClient applies the chosen origin policy without changing redirect behavior.
//
// Args:
//
//	origin: Service origin to bind.
//	token: Optional origin-bound credential.
//	transport: Optional HTTP transport.
//	allowInsecureHTTP: Whether non-loopback HTTP was explicitly selected.
//
// Returns:
//
//	Bound client, or a configuration error.
//
// Errors:
//
//	Rejects unsafe origins or invalid credential characters.
func newClient(origin, token string, transport http.RoundTripper, allowInsecureHTTP bool) (*Client, error) {
	parse := ParseOrigin
	if allowInsecureHTTP {
		parse = ParseOriginWithInsecureHTTP
	}
	parsed, err := parse(origin)
	if err != nil {
		return nil, err
	}
	if strings.IndexFunc(token, func(char rune) bool { return char < 33 || char > 126 }) != -1 {
		return nil, &Error{Code: "invalid_credential"}
	}
	return &Client{origin: parsed, token: token, http: &http.Client{
		Transport:     transport,
		Timeout:       requestTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// Origin 返回传输所绑定的规范化地址，不暴露凭证或可变 URL。
//
// Returns:
//
//	规范化服务 origin；nil 或未初始化的客户端返回空字符串。
func (c *Client) Origin() string {
	if c == nil || c.origin == nil {
		return ""
	}
	return c.origin.String()
}

// DoJSON 执行单次有限期请求；取消仅取消本地请求，不代表取消云端任务。
//
// Args:
//
//	ctx: 调用方上下文。
//	method: 明确的 HTTP 方法。
//	path: /api/v1 下的 API 路径，不包含 origin 或 query。
//	query: 查询参数，不得包含凭证。
//	body: 可 JSON 编码的请求；nil 不发送请求体。
//	result: JSON 接收目标；nil 表示无返回体。
//
// Returns:
//
//	单次请求错误，或 nil。
//
// Errors:
//
//	返回安全的网络、状态码或响应契约错误，不回显原始服务响应。
func (c *Client) DoJSON(ctx context.Context, method, path string, query url.Values, body, result any) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	request, err := c.jsonRequest(ctx, method, path, query, body)
	if err != nil {
		return err
	}
	response, err := c.http.Do(request)
	if err != nil {
		return &Error{Code: "transport_error", cause: err}
	}
	defer func() { _ = response.Body.Close() }()
	c.observeResponse(response)
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if response.StatusCode == http.StatusUpgradeRequired {
			return c.statusError(response)
		}
		return &Error{Code: responseCode(path, response), Status: response.StatusCode}
	}
	if result == nil {
		return nil
	}
	return decodeResponse(response.Body, result)
}

// responseCode 仅从明确的采集或回合冲突错误中读取白名单原因，不输出响应正文。
//
// Args:
//
//	endpoint: 当前请求路径。
//	response: 由调用方负责关闭的错误响应。
//
// Returns:
//
//	已知业务原因或通用 HTTP 错误码。
func responseCode(endpoint string, response *http.Response) string {
	status := response.StatusCode
	if endpoint == "/api/v1/ccneed/kbs/start" && (status == 400 || status == 409 || status == 422) {
		if code := allowlistedStartReason(response.Body); code != "" {
			return code
		}
		return statusCode(status)
	}
	if status == http.StatusConflict && isTurnConflictEndpoint(endpoint) {
		if code := allowlistedConflictCode(response.Body); code != "" {
			return code
		}
	}
	return statusCode(status)
}

// isTurnConflictEndpoint 判断路径是否为可能返回结构化 409 的回合提交或恢复接口。
//
// Args:
//
//	endpoint: 规范化后的请求路径。
//
// Returns:
//
//	路径匹配单会话 /turns 或 /resume 时为真。
func isTurnConflictEndpoint(endpoint string) bool {
	rest, ok := strings.CutPrefix(endpoint, "/api/v1/ccneed/threads/")
	if !ok {
		return false
	}
	for _, suffix := range []string{"/turns", "/resume"} {
		if threadID, matched := strings.CutSuffix(rest, suffix); matched {
			return threadID != "" && !strings.Contains(threadID, "/")
		}
	}
	return false
}

// allowlistedStartReason 仅从采集启动失败响应中提取白名单 reason_code。
//
// Args:
//
//	body: 服务端错误响应正文。
//
// Returns:
//
//	允许公开的采集错误码，未命中时返回空字符串。
func allowlistedStartReason(body io.Reader) string {
	var result struct {
		Detail struct {
			Reason string `json:"reason_code"`
		} `json:"detail"`
	}
	if decodeResponse(io.LimitReader(body, 16*1024), &result) != nil {
		return ""
	}
	switch result.Detail.Reason {
	case "insufficient_credits", "quote_changed", "invalid_prepared_plan", "idempotency_plan_conflict",
		"invalid_platform_quota", "invalid_keyword_plan", "invalid_collection_sort", "kb_not_ready", "unsupported_content_scope":
		return result.Detail.Reason
	}
	return ""
}

// allowlistedConflictCode 仅从回合 409 响应中提取白名单冲突码，绝不回显任意服务端文案。
//
// Args:
//
//	body: 服务端 409 错误响应正文。
//
// Returns:
//
//	允许公开的冲突错误码，未命中时返回空字符串。
func allowlistedConflictCode(body io.Reader) string {
	var envelope struct {
		Detail json.RawMessage `json:"detail"`
	}
	if decodeResponse(io.LimitReader(body, 16*1024), &envelope) != nil || len(envelope.Detail) == 0 {
		return ""
	}
	var detailText string
	if json.Unmarshal(envelope.Detail, &detailText) == nil {
		if detailText == "action_stale" {
			return "action_stale"
		}
		return ""
	}
	var detail struct {
		Code   string `json:"code"`
		Reason string `json:"reason_code"`
	}
	if json.Unmarshal(envelope.Detail, &detail) != nil {
		return ""
	}
	candidate := detail.Code
	if candidate == "" {
		candidate = detail.Reason
	}
	switch candidate {
	case "external_wait_active", "action_stale", "upload_file_unavailable":
		return candidate
	}
	return ""
}

// jsonRequest 只在已绑定 origin 的 /api/v1 路径构造请求。
//
// Args:
//
//	ctx: 已有限期的上下文。
//	method: HTTP 方法。
//	endpoint: 未包含查询的绝对 API 路径。
//	query: 查询参数。
//	body: JSON 请求对象或 nil。
//
// Returns:
//
//	携带当前 origin 凭证的请求，或构造错误。
//
// Errors:
//
//	返回路径、JSON 编码或 HTTP 方法错误；不回显请求内容。
func (c *Client) jsonRequest(ctx context.Context, method, endpoint string, query url.Values, body any) (*http.Request, error) {
	if !validEndpoint(endpoint) {
		return nil, &Error{Code: "invalid_endpoint"}
	}
	var encoded []byte
	if body != nil {
		var err error
		encoded, err = json.Marshal(body)
		if err != nil {
			return nil, &Error{Code: "request_encoding", cause: err}
		}
	}
	target := *c.origin
	target.Path, target.RawQuery = endpoint, query.Encode()
	request, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(encoded))
	if err != nil {
		return nil, &Error{Code: "invalid_request", cause: err}
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	c.attachClientVersion(request)
	return request, nil
}

// validEndpoint 拒绝 origin 替换、路径规范化及嵌入查询。
//
// Args:
//
//	endpoint: 请求路径。
//
// Returns:
//
//	规范化的 /api/v1 子路径时为 true。
func validEndpoint(endpoint string) bool {
	return strings.HasPrefix(endpoint, "/api/v1/") && path.Clean(endpoint) == endpoint &&
		!strings.ContainsAny(endpoint, "?#\\")
}

// decodeResponse 限制内存占用，并拒绝无效或多份 JSON 响应。
//
// Args:
//
//	body: 响应字节流。
//	result: 解码目标。
//
// Returns:
//
//	解码错误，或 nil。
//
// Errors:
//
//	返回读取失败、超过 4 MiB 或 JSON 契约错误，不包含响应内容。
func decodeResponse(body io.Reader, result any) error {
	data, err := io.ReadAll(io.LimitReader(body, maxJSONBytes+1))
	if err != nil {
		return &Error{Code: "response_read", cause: err}
	}
	if len(data) > maxJSONBytes {
		return &Error{Code: "response_too_large"}
	}
	if err := json.Unmarshal(data, result); err != nil {
		return &Error{Code: "invalid_response", cause: errors.New("response JSON does not match expected contract")}
	}
	return nil
}
