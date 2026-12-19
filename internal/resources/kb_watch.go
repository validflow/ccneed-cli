package resources

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/validflow/ccneed-cli/internal/api"
)

// KBWatchResult 汇总有界观察结束时的知识库快照与停止原因。
type KBWatchResult struct {
	KnowledgeBase
	StopReason string `json:"stop_reason"`
}

// ValidateKBWatchTimeout 限制知识库采集观察期限，不允许无界阻塞。
//
// Args:
//
//	timeout: 本地观察的最大时长。
//
// Returns:
//
//	参数错误，或 nil。
//
// Errors:
//
//	时长小于一秒或超过十分钟时返回 invalid_input。
func ValidateKBWatchTimeout(timeout time.Duration) error {
	if timeout < time.Second || timeout > 10*time.Minute {
		return &api.Error{Code: "invalid_input"}
	}
	return nil
}

// WatchKnowledgeBase 有期限地轮询知识库状态，直到可用、失败、取消或超时。
//
// Args:
//
//	ctx: 宿主取消上下文；取消只停止本地观察，不取消云端采集。
//	id: 已有知识库正整数标识。
//	timeout: 一秒到十分钟的本地观察期限。
//
// Returns:
//
//	最近一次公开知识库快照及停止原因，或查询错误。
//
// Errors:
//
//	参数非法、权限不足、不存在或传输错误时返回错误；超时不代表云端失败。
func (c *Client) WatchKnowledgeBase(ctx context.Context, id int64, timeout time.Duration) (KBWatchResult, error) {
	if id <= 0 {
		return KBWatchResult{}, &api.Error{Code: "invalid_input"}
	}
	if err := ValidateKBWatchTimeout(timeout); err != nil {
		return KBWatchResult{}, err
	}
	observation, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return c.observeKB(ctx, observation, id)
}

// observeKB 保留最近一次可信知识库快照，在终态或超时后立即交回宿主。
//
// Args:
//
//	ctx: 宿主原始上下文。
//	observation: 施加本地截止期限的观察上下文。
//	id: 知识库正整数标识。
//
// Returns:
//
//	知识库状态快照与停止原因，或查询错误。
//
// Errors:
//
//	网络、权限、协议或宿主取消时返回错误。
func (c *Client) observeKB(ctx, observation context.Context, id int64) (KBWatchResult, error) {
	last := KnowledgeBase{ID: id, Platforms: []string{}}
	for {
		status, err := c.KnowledgeBaseStatus(observation, id)
		if err != nil {
			if observation.Err() != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
				return KBWatchResult{KnowledgeBase: last, StopReason: "timeout"}, nil
			}
			return KBWatchResult{}, err
		}
		last = status
		if reason := kbStopReason(status); reason != "" {
			return KBWatchResult{KnowledgeBase: status, StopReason: reason}, nil
		}
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-observation.Done():
			timer.Stop()
			if ctx.Err() != nil {
				return KBWatchResult{}, ctx.Err()
			}
			return KBWatchResult{KnowledgeBase: last, StopReason: "timeout"}, nil
		case <-timer.C:
		}
	}
}

var kbActiveRunReasons = map[string]string{
	"queued":     "running",
	"collecting": "running",
	"cleaning":   "running",
	"analyzing":  "running",
	"running":    "running",
	"pending":    "running",
	"failed":     "failed",
	"error":      "failed",
	"canceled":   "canceled",
	"cancelled":  "canceled",
	"completed":  "ready",
	"succeeded":  "ready",
	"success":    "ready",
}

// kbStopReason 判断知识库是否到达可停止本地观察的终态或就绪态。
//
// Args:
//
//	kb: 经协议校验的知识库公开状态。
//
// Returns:
//
//	停止原因（ready/failed/canceled/deleted），仍在采集中则返回空字符串。
func kbStopReason(kb KnowledgeBase) string {
	if nonEmptyPtr(kb.DeletedAt) {
		return "deleted"
	}
	if kb.ActiveRunStatus != nil {
		if state := kbActiveRunReasons[strings.ToLower(strings.TrimSpace(*kb.ActiveRunStatus))]; state == "running" {
			return ""
		} else if state != "" {
			return state
		}
	}
	if nonEmptyPtr(kb.FailureReason) && !kb.CanSelect {
		return "failed"
	}
	if kb.CanSelect {
		return "ready"
	}
	return ""
}

// nonEmptyPtr 判断可选字符串指针是否包含非空文本。
//
// Args:
//
//	value: 可选字符串指针。
//
// Returns:
//
//	非空且去空白后有内容时为真。
func nonEmptyPtr(value *string) bool {
	return value != nil && strings.TrimSpace(*value) != ""
}
