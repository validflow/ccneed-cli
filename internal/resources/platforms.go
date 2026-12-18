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
	MinQuota             *int     `json:"min_quota,omitempty"`
	Name                 string   `json:"name"`
	Domain               string   `json:"domain,omitempty"`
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
	if !validPlatformListing(result) {
		return PlatformListing{}, &api.Error{Code: "invalid_response"}
	}
	return result, nil
}

// validPlatformListing 校验平台列表及其附带的能力矩阵与平台画像完整性。
//
// Args:
//
//	listing: 服务端返回的平台清单。
//
// Returns:
//
//	所有平台 ID 合法且可选能力/画像映射与平台列表一致时为真。
func validPlatformListing(listing PlatformListing) bool {
	if listing.Platforms == nil {
		return false
	}
	for _, id := range listing.Platforms {
		if !platformID.MatchString(id) {
			return false
		}
	}
	return validPlatformCapabilities(listing.Platforms, listing.CollectionCapabilities) &&
		validPlatformProfiles(listing.Platforms, listing.PlatformProfiles)
}

// validPlatformCapabilities 检查可选平台采集能力映射是否与平台列表一致。
//
// Args:
//
//	platforms: 服务端返回的平台 ID 列表。
//	capabilities: 可选的平台采集能力映射。
//
// Returns:
//
//	未返回能力映射，或每个平台都有完整采集选项时为真。
func validPlatformCapabilities(platforms []string, capabilities map[string]PlatformCapability) bool {
	if capabilities == nil {
		return true
	}
	if len(capabilities) != len(platforms) {
		return false
	}
	for _, id := range platforms {
		capability, ok := capabilities[id]
		if !ok || !validPlatformCapability(capability) {
			return false
		}
	}
	return true
}

// validPlatformProfiles 检查可选平台画像映射是否与平台列表一致。
//
// Args:
//
//	platforms: 服务端返回的平台 ID 列表。
//	profiles: 可选的平台画像映射。
//
// Returns:
//
//	未返回画像映射，或每个平台都有非空画像数据时为真。
func validPlatformProfiles(platforms []string, profiles map[string]json.RawMessage) bool {
	if profiles == nil {
		return true
	}
	if len(profiles) != len(platforms) {
		return false
	}
	for _, id := range platforms {
		if len(profiles[id]) == 0 {
			return false
		}
	}
	return true
}

// validPlatformCapability 检查平台规则是否包含可展示的名称和必需选项。
//
// Args:
//
//	capability: 服务端返回的单个平台规则。
//
// Returns:
//
//	电商平台名称和采集范围非空，或社媒平台名称和三组选项均非空时为真。
func validPlatformCapability(capability PlatformCapability) bool {
	if (capability.MinQuota != nil && *capability.MinQuota <= 0) || capability.Name == "" || len(capability.AllowedContentScopes) == 0 {
		return false
	}
	if capability.Domain == "commerce" {
		return true
	}
	return len(capability.AllowedMedia) > 0 && len(capability.AllowedSorts) > 0
}
