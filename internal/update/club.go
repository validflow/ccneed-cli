package update

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/validflow/ccneed-cli/internal/version"
)

const clubReleaseURL = "https://ccneed.ai/api/v1/client/cli-release"

// ClubSource 查询官方正式服公开 CLI 版本清单，不携带任何认证凭证。
type ClubSource struct {
	address   string
	transport http.RoundTripper
}

// NewClubSource 构造指向正式服公开版本端点的检查源。
//
// Args:
//
//	transport: HTTP 传输边界；nil 使用默认传输。
//
// Returns:
//
//	不含凭证的公开版本源。
func NewClubSource(transport http.RoundTripper) *ClubSource {
	return &ClubSource{address: clubReleaseURL, transport: transport}
}

// Latest 请求公开 cli-release 端点，仅接受通过稳定 SemVer 校验的版本号。
//
// Args:
//
//	ctx: 带有期限的检查上下文。
//
// Returns:
//
//	稳定版本号，或安全错误。
//
// Errors:
//
//	拒绝重定向、超时、超限响应和非法版本。
func (s *ClubSource) Latest(ctx context.Context) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.address, nil)
	if err != nil {
		return "", errors.New("club release request unavailable")
	}
	request.Header.Set("Accept", "application/json")
	client := &http.Client{
		Transport:     s.transport,
		Timeout:       2 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		return "", errors.New("club release source unavailable")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return "", errors.New("club release metadata unavailable")
	}
	return decodeClubRelease(response.Body)
}

// decodeClubRelease 解析公开版本清单并拒绝超限或非稳定版本。
//
// Args:
//
//	body: 公开响应体。
//
// Returns:
//
//	规范化的稳定版本号，或契约错误。
//
// Errors:
//
//	响应超限、JSON 非法或版本号非稳定时返回错误。
func decodeClubRelease(body io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(body, 8193))
	if err != nil || len(data) > 8192 {
		return "", errors.New("invalid club release response")
	}
	var payload struct {
		LatestVersion string `json:"latest_version"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return "", errors.New("invalid club release response")
	}
	latest := version.Normalize(payload.LatestVersion)
	if latest == "" {
		return "", errors.New("no stable club release available")
	}
	return latest, nil
}

// FallbackSource 按顺序尝试多个公开版本源，主源不可用时回退到备用源。
type FallbackSource struct {
	sources []Source
}

// NewFallbackSource 组合多个无凭证的公开版本源。
//
// Args:
//
//	sources: 按优先级排列的版本源列表。
//
// Returns:
//
//	按顺序降级查询的组合来源。
func NewFallbackSource(sources ...Source) *FallbackSource {
	return &FallbackSource{sources: sources}
}

// Latest 依次尝试各公开来源，返回首个合法稳定版本。
//
// Args:
//
//	ctx: 检查上下文。
//
// Returns:
//
//	首个成功返回的稳定版本号，或最后一个错误。
//
// Errors:
//
//	所有来源均失败或未配置来源时返回错误。
func (s *FallbackSource) Latest(ctx context.Context) (string, error) {
	var lastErr error
	for _, source := range s.sources {
		if source == nil {
			continue
		}
		latest, err := source.Latest(ctx)
		if err == nil && version.IsStable(latest) {
			return latest, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		return "", errors.New("no update source configured")
	}
	return "", lastErr
}
