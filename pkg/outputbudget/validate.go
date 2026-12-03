// Package outputbudget validates client-specified generation limits before routing or billing.
package outputbudget

import (
	"bytes"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const GatewayLimit = math.MaxInt32 / 2
const outputBudgetCheckedKey = "verified_output_budget_model"

type checkedRequest struct {
	model             string
	legacyIfForwarded *types.NewAPIError
}

// LegacyIfForwarded is set only when a feasible explicit completion budget
// shadows an out-of-spec legacy value. Each selected route decides if it is used.
func LegacyIfForwarded(c *gin.Context) *types.NewAPIError {
	v, _ := c.Get(outputBudgetCheckedKey)
	checked, _ := v.(checkedRequest)
	return checked.legacyIfForwarded
}

func isChatInputPath(path string) bool {
	return path == "/v1/chat/completions" || path == "/pg/chat/completions"
}

func SupportsPath(path string) bool { return isChatInputPath(path) || path == "/v1/responses" }

func ValidateValue(modelName, param string, requested uint) *types.NewAPIError {
	if requested == 0 {
		return nil
	}
	return checkOutputValue(modelName, param, uint64(requested), "")
}

func checkOutputValue(modelName, param string, requested uint64, overflow string) *types.NewAPIError {
	limit := model.VerifiedOutputTokenLimit(modelName)
	if limit == 0 || limit > GatewayLimit {
		limit, modelName = GatewayLimit, ""
	}
	if overflow == "" && requested <= limit {
		return nil
	}
	cause := &types.OutputTokenParamError{Param: param, Requested: requested, RequestedDecimal: overflow, Limit: limit, Model: modelName}
	return types.NewErrorWithStatusCode(cause, types.ErrorCodeMaxTokensExceeded, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
}

// ValidateRequest runs after authorization and before channel selection.
// Direct relay entries also call it; requests validated by Distribute reuse the result.
func ValidateRequest(c *gin.Context, modelName string) *types.NewAPIError {
	path := c.Request.URL.Path
	if !SupportsPath(path) || !strings.HasPrefix(c.ContentType(), "application/json") {
		return nil
	}
	if v, ok := c.Get(outputBudgetCheckedKey); ok {
		if checked, valid := v.(checkedRequest); valid && checked.model == modelName {
			return nil
		}
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	body, err := storage.Bytes()
	if err != nil {
		return types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}
	rejection, conditional := inspectJSON(path, modelName, body)
	if rejection != nil {
		c.Set(constant.RequestLogStreamKey, gjson.GetBytes(body, "stream").Bool())
		return rejection
	}
	c.Set(outputBudgetCheckedKey, checkedRequest{model: modelName, legacyIfForwarded: conditional})
	return nil
}

// CheckJSON reports only a certain parameter error when no route is available.
// An exhausted token can legitimately need a quota reminder for a valid budget.
func CheckJSON(path, modelName string, body []byte) *types.NewAPIError {
	immediate, _ := inspectJSON(path, modelName, body)
	return immediate
}

// A raw-body channel may interpret repeated top-level fields differently from
// the DTO. Decode only their presence and bounded numeric values, never messages.
func inspectJSON(path, modelName string, body []byte) (immediate, legacyIfForwarded *types.NewAPIError) {
	if !SupportsPath(path) {
		return nil, nil
	}
	var wire struct {
		Model      wireModel  `json:"model"`
		Legacy     wireBudget `json:"max_tokens"`
		Completion wireBudget `json:"max_completion_tokens"`
		Output     wireBudget `json:"max_output_tokens"`
	}
	// The normal request decoder reports malformed JSON and other parameter errors.
	if err := common.Unmarshal(body, &wire); err != nil {
		return nil, nil
	}
	if modelName == "" {
		modelName = wire.Model.name
	}
	if path == "/v1/responses" {
		return wire.Output.validate(modelName, "max_output_tokens", wire.Model.duplicate), nil
	}
	return inspectChat(modelName, wire.Legacy, wire.Completion, wire.Model.duplicate)
}

func inspectChat(modelName string, legacy, completion wireBudget, duplicateModel bool) (immediate, legacyIfForwarded *types.NewAPIError) {
	if err := completion.validate(modelName, "max_completion_tokens", duplicateModel); err != nil {
		return err, nil
	}
	err := legacy.validate(modelName, "max_tokens", duplicateModel)
	// The historic integer bound applied to both fields, even on converted routes.
	if err != nil && err.GetErrorCode() == types.ErrorCodeMaxTokensExceeded && completion.value > 0 && legacy.overflow == "" && legacy.value <= GatewayLimit {
		return nil, err
	}
	return err, nil
}

// ValidateChatValues shares the JSON budget rules for decoded form requests.
func ValidateChatValues(c *gin.Context, modelName string, legacy, completion uint) *types.NewAPIError {
	err, conditional := inspectChat(modelName, wireBudget{count: 1, value: uint64(legacy)}, wireBudget{count: 1, value: uint64(completion)}, false)
	c.Set(outputBudgetCheckedKey, checkedRequest{model: modelName, legacyIfForwarded: conditional})
	return err
}

type wireModel struct {
	name            string
	seen, duplicate bool
}

func (m *wireModel) UnmarshalJSON(value []byte) error {
	m.duplicate = m.seen
	m.seen = true
	return common.Unmarshal(value, &m.name)
}

type wireBudget struct {
	count    uint8
	value    uint64
	overflow string
	invalid  bool
}

func (v *wireBudget) UnmarshalJSON(raw []byte) error {
	if v.count > 0 {
		v.count = 2
		return nil
	}
	v.count = 1
	if bytes.Equal(raw, []byte("null")) {
		return nil
	}
	for _, c := range raw {
		if c < '0' || c > '9' {
			v.invalid = true
			return nil
		}
	}
	if len(raw) <= 20 {
		n, err := strconv.ParseUint(string(raw), 10, 64)
		if err == nil {
			v.value = n
			return nil
		}
	}
	if len(raw) <= 32 {
		v.overflow = string(raw)
	} else {
		v.overflow = fmt.Sprintf("%s…（%d 位）", raw[:16], len(raw))
	}
	return nil
}

func (v wireBudget) validate(modelName, field string, duplicateModel bool) *types.NewAPIError {
	if v.count == 0 {
		return nil
	}
	if duplicateModel {
		return invalidOutputParam("model", true)
	}
	if v.count > 1 || v.invalid {
		return invalidOutputParam(field, v.count > 1)
	}
	if v.value == 0 && v.overflow == "" {
		return nil
	}
	return checkOutputValue(modelName, field, v.value, v.overflow)
}

func invalidOutputParam(param string, duplicate bool) *types.NewAPIError {
	return types.NewErrorWithStatusCode(&types.OutputTokenParamError{Param: param, Duplicate: duplicate}, types.ErrorCodeBadRequestBody, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
}
