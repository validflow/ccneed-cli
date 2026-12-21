// Package update 检查公开稳定发行，离线或检查失败不影响产品命令。
package update

import (
	"context"
	"time"

	"github.com/validflow/ccneed-cli/internal/version"
)

const (
	refreshTTL     = 4 * time.Hour
	failureBackoff = 15 * time.Minute
)

// Record 是不含凭证的共享更新状态，由 Go CLI 和宿主 Hook 共同读写。
type Record struct {
	CheckedAt      time.Time `json:"checked_at,omitempty"`
	FailedAt       time.Time `json:"failed_at,omitempty"`
	Version        string    `json:"latest_version,omitempty"`
	MinVersion     string    `json:"min_version,omitempty"`
	SkippedVersion string    `json:"skipped_version,omitempty"`
	AutoUpdate     bool      `json:"auto_update,omitempty"`
	CLIVersion     string    `json:"cli_version,omitempty"`
}

// Cache 只保存公开版本信息，不得保存账号或 API 凭证。
type Cache interface {
	Load() (Record, error)
	Save(Record) error
}

// Source 提供当前公开稳定版本，不接受产品 API 的认证信息。
type Source interface {
	Latest(context.Context) (string, error)
}

// Checker 组合版本来源、缓存与时钟；依赖在构造时确定。
type Checker struct {
	source Source
	cache  Cache
	now    func() time.Time
}

// New 创建带刷新窗口与失败退避的更新检测器。
//
// Args:
//
//	source: 公开发行来源。
//	cache: 更新缓存；读取或写入失败不影响命令。
//	now: 可注入当前 UTC 时刻的函数。
//
// Returns:
//
//	有限期检查器。
func New(source Source, cache Cache, now func() time.Time) *Checker {
	return &Checker{source: source, cache: cache, now: now}
}

// Check 返回应提醒的新稳定版本；所有检查错误都降级并采用短退避。
//
// Args:
//
//	ctx: 检查上下文，可由调用方提前取消。
//	current: 当前 CLI 版本，开发版本不查询网络。
//
// Returns:
//
//	应提醒的稳定版本，或空字符串。
func (c *Checker) Check(ctx context.Context, current string) string {
	if !version.IsStable(current) {
		return ""
	}
	now := c.now()
	record, err := c.cache.Load()
	if err != nil {
		record = Record{}
	}
	if needsRefresh(record, now) {
		record = c.refresh(ctx, record, current, now)
	}
	return reminderVersion(record, current)
}

// RecordRelease 将同源业务响应头返回的公开版本写入缓存，保留用户偏好。
//
// Args:
//
//	current: 当前稳定 CLI 版本。
//	latest: 响应头中的最新稳定版本或空字符串。
//	minimum: 响应头中的最低兼容稳定版本或空字符串。
func (c *Checker) RecordRelease(current, latest, minimum string) {
	if !version.IsStable(current) {
		return
	}
	normLatest := version.Normalize(latest)
	normMin := version.Normalize(minimum)
	if normLatest == "" && normMin == "" {
		return
	}
	record, err := c.cache.Load()
	if err != nil {
		record = Record{}
	}
	record.CheckedAt = c.now()
	record.FailedAt = time.Time{}
	record.CLIVersion = version.Normalize(current)
	if normLatest != "" {
		record.Version = normLatest
	}
	if normMin != "" {
		record.MinVersion = normMin
	}
	_ = c.cache.Save(record)
}

// needsRefresh 判断缓存是否超过刷新周期且不在失败退避期内。
//
// Args:
//
//	record: 当前缓存状态。
//	now: 当前 UTC 时刻。
//
// Returns:
//
//	需要触发一次网络检查时返回 true。
func needsRefresh(record Record, now time.Time) bool {
	if !record.FailedAt.IsZero() {
		sinceFailure := now.Sub(record.FailedAt)
		if sinceFailure >= 0 && sinceFailure < failureBackoff {
			return false
		}
	}
	if record.CheckedAt.IsZero() {
		return true
	}
	age := now.Sub(record.CheckedAt)
	return age < 0 || age >= refreshTTL
}

// refresh 执行一次有限期版本查询，失败时保留已有最新记录并写短退避时间戳。
//
// Args:
//
//	ctx: 调用方上下文。
//	record: 刷新前的缓存状态。
//	current: 当前稳定 CLI 版本。
//	now: 当前 UTC 时刻。
//
// Returns:
//
//	刷新后的缓存状态。
func (c *Checker) refresh(ctx context.Context, record Record, current string, now time.Time) Record {
	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	record.CLIVersion = version.Normalize(current)
	latest, fetchErr := c.source.Latest(reqCtx)
	if fetchErr != nil {
		record.FailedAt = now
		_ = c.cache.Save(record)
		return record
	}
	record.CheckedAt = now
	record.FailedAt = time.Time{}
	record.Version = latest
	_ = c.cache.Save(record)
	return record
}

// reminderVersion 依据最新、最低兼容与跳过版本决定本次是否需要提醒。
//
// Args:
//
//	record: 当前更新状态。
//	current: 当前 CLI 版本。
//
// Returns:
//
//	需要提醒的新稳定版本，或空字符串。
func reminderVersion(record Record, current string) string {
	if !version.NewerStable(record.Version, current) {
		return ""
	}
	required := version.NewerStable(record.MinVersion, current)
	if !required && version.Equal(record.Version, record.SkippedVersion) {
		return ""
	}
	return record.Version
}
