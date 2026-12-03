package types

import (
	"errors"
	"fmt"
	"strconv"
)

// OutputTokenParamError records only the client-facing parameter and numeric budget.
// A blank model denotes the gateway's integer bound.
type OutputTokenParamError struct {
	Param            string
	Requested        uint64
	RequestedDecimal string // bounded display for a positive integer larger than uint64
	Duplicate        bool
	Limit            uint64
	Model            string
}

func (e *OutputTokenParamError) Error() string {
	if e.Duplicate {
		return fmt.Sprintf("请求中的 %s 重复，请只保留一个值。", e.Param)
	}
	if e.Limit == 0 {
		return fmt.Sprintf("%s 必须是可表示的非负整数", e.Param)
	}
	requested := e.RequestedDecimal
	if requested == "" {
		requested = strconv.FormatUint(e.Requested, 10)
	}
	if e.Model == "" {
		return fmt.Sprintf("%s=%s 超过接口允许的上限 %d，请调低此参数后重试。", e.Param, requested, e.Limit)
	}
	return fmt.Sprintf("%s=%s 超过模型 %s 的最大输出 %d tokens，请调低此参数后重试。", e.Param, requested, e.Model, e.Limit)
}

func (e *NewAPIError) OutputTokenParamError() *OutputTokenParamError {
	if e.GetErrorType() != ErrorTypeNewAPIError || (e.errorCode != ErrorCodeMaxTokensExceeded && e.errorCode != ErrorCodeBadRequestBody) {
		return nil
	}
	var param *OutputTokenParamError
	errors.As(e.Err, &param)
	return param
}
