package resources

import (
	"context"
	"fmt"
	"net/http"

	"github.com/validflow/ccneed-cli/internal/api"
)

// RunSettlement 保留未结算与零费用的区别，金额和计费条数均来自本次账单。
type RunSettlement struct {
	Status           string `json:"status"`
	DeductedCredits  *int64 `json:"deducted_credits,omitempty"`
	ActualTotal      *int64 `json:"actual_total,omitempty"`
	FinalPayment     *int64 `json:"final_payment,omitempty"`
	RefundAmount     *int64 `json:"refund_amount,omitempty"`
	SupplementAmount *int64 `json:"supplement_amount,omitempty"`
}

// CollectionResult 只展示原任务的进度、实际条数和结算。
type CollectionResult struct {
	KBID    int64 `json:"kb_id"`
	TaskRun struct {
		ID                 int64         `json:"id"`
		Status             string        `json:"status"`
		IsTerminal         *bool         `json:"is_terminal,omitempty"`
		TargetCount        *int64        `json:"target_count,omitempty"`
		ActualCount        *int64        `json:"actual_count,omitempty"`
		PostActualCount    *int64        `json:"post_actual_count,omitempty"`
		CommentActualCount *int64        `json:"comment_actual_count,omitempty"`
		CleanedCount       *int64        `json:"cleaned_count,omitempty"`
		CleanTargetCount   *int64        `json:"clean_target_count,omitempty"`
		AvailableItemCount *int64        `json:"available_item_count,omitempty"`
		Settlement         RunSettlement `json:"settlement"`
	} `json:"task_run"`
}

// CollectionRun 按用户提供的两个标识查询采集，避免误用补采后的最新任务。
//
// Args:
//
//	ctx: 当前命令的请求上下文。
//	kbID: 创建或补采返回的知识库编号。
//	runID: 这一次提交返回的任务编号。
//
// Returns:
//
//	服务端确认的任务进度和本次账单，或错误。
//
// Errors:
//
//	无效编号、鉴权失败、网络错误或响应与任务不符时拒绝返回数据。
func (c *Client) CollectionRun(ctx context.Context, kbID, runID int64) (CollectionResult, error) {
	if kbID <= 0 || runID <= 0 {
		return CollectionResult{}, &api.Error{Code: "invalid_input"}
	}
	path := fmt.Sprintf("/api/v1/usight-agent/kbs/%d/runs/%d", kbID, runID)
	var result CollectionResult
	if err := c.api.DoJSON(ctx, http.MethodGet, path, nil, nil, &result); err != nil {
		return CollectionResult{}, err
	}
	run := result.TaskRun
	if result.KBID != kbID || run.ID != runID || run.Status == "" || !run.Settlement.valid() {
		return CollectionResult{}, &api.Error{Code: "invalid_response"}
	}
	return result, nil
}

// valid 确认已知状态和字段完整性，避免把未知费用解释成零。
//
// Returns:
//
//	各项金额与结算状态一致时为真。
func (s RunSettlement) valid() bool {
	hasFinal := s.ActualTotal != nil || s.FinalPayment != nil || s.RefundAmount != nil || s.SupplementAmount != nil
	switch s.Status {
	case "unavailable":
		return !hasFinal && s.DeductedCredits == nil
	case "pending":
		return !hasFinal && s.DeductedCredits != nil && *s.DeductedCredits >= 0
	case "settled":
		return s.balanced()
	}
	return false
}

// balanced 校验预扣与最终费用之差，只验证服务端金额，不按采集数量计算价格。
//
// Returns:
//
//	金额齐全且退款与补扣正确反映价差时为真。
func (s RunSettlement) balanced() bool {
	for _, value := range []*int64{s.DeductedCredits, s.ActualTotal, s.FinalPayment, s.RefundAmount, s.SupplementAmount} {
		if value == nil || *value < 0 {
			return false
		}
	}
	delta := *s.FinalPayment - *s.DeductedCredits
	return *s.RefundAmount == max(-delta, 0) && *s.SupplementAmount == max(delta, 0)
}
