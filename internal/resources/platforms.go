package resources

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"

	"github.com/validflow/ccneed-cli/internal/api"
)

var platformID = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// PlatformListing 包含当前服务允许采集的正式平台 ID，不维护本地平台枚举。
type PlatformListing struct {
	Platforms              []string                      `json:"platforms"`
	CollectionCapabilities map[string]PlatformCapability `json:"collection_capabilities,omitempty"`
	CollectionOptionLabels map[string]map[string]string  `json:"collection_option_labels,omitempty"`
	PlatformProfiles       map[string]json.RawMessage    `json:"platform_profiles,omitempty"`
}

// PlatformCapability 包含服务端公布的平台采集选项。
type PlatformCapability struct {
	Name                 string   `json:"name"`
	AllowedMedia         []string `json:"allowed_media"`
	AllowedContentScopes []string `json:"allowed_content_scopes"`
	AllowedSorts         []string `json:"allowed_sorts"`
}

// AvailablePlatforms 查询当前环境的可采集平台，不创建知识库或启动采集。
//
// Args:
//
//	ctx: 本次只读查询的上下文。
//
// Returns:
//
//	服务端返回的平台列表及可选的平台能力与画像，或安全错误；显式空列表表示当前没有可用平台。
//
// Errors:
//
//	认证、传输、缺少列表或平台 ID 格式无效时失败，不回退到内置平台。
func (c *Client) AvailablePlatforms(ctx context.Context) (PlatformListing, error) {
	var result PlatformListing
	query := url.Values{"include_profiles": {"true"}}
	if err := c.api.DoJSON(ctx, http.MethodGet, "/api/v1/insightflow/available-platforms", query, nil, &result); err != nil {
		return PlatformListing{}, err
	}
	if result.Platforms == nil {
		return PlatformListing{}, &api.Error{Code: "invalid_response"}
	}
	for _, id := range result.Platforms {
		if !platformID.MatchString(id) {
			return PlatformListing{}, &api.Error{Code: "invalid_response"}
		}
		if result.CollectionCapabilities != nil {
			capability, ok := result.CollectionCapabilities[id]
			if !ok || !validPlatformCapability(capability) {
				return PlatformListing{}, &api.Error{Code: "invalid_response"}
			}
		}
		if result.PlatformProfiles != nil {
			profile, ok := result.PlatformProfiles[id]
			if !ok || len(profile) == 0 {
				return PlatformListing{}, &api.Error{Code: "invalid_response"}
			}
		}
	}
	if result.CollectionCapabilities != nil && len(result.CollectionCapabilities) != len(result.Platforms) {
		return PlatformListing{}, &api.Error{Code: "invalid_response"}
	}
	if result.PlatformProfiles != nil && len(result.PlatformProfiles) != len(result.Platforms) {
		return PlatformListing{}, &api.Error{Code: "invalid_response"}
	}
	return result, nil
}

// validPlatformCapability 检查平台规则是否包含可展示的名称和完整选项。
//
// Args:
//
//	capability: 服务端返回的单个平台规则。
//
// Returns:
//
//	名称和三组选项均非空时为真。
func validPlatformCapability(capability PlatformCapability) bool {
	return capability.Name != "" && len(capability.AllowedMedia) > 0 && len(capability.AllowedContentScopes) > 0 && len(capability.AllowedSorts) > 0
}
