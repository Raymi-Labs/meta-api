package helper

import (
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/gin-gonic/gin"
)

func ResolveIncomingBillingExprRequestInput(c *gin.Context, info *relaycommon.RelayInfo) (billingexpr.RequestInput, error) {
	if info != nil && info.BillingRequestInput != nil {
		input := cloneRequestInput(*info.BillingRequestInput)
		merged := cloneStringMap(info.RequestHeaders)
		for k, v := range input.Headers {
			merged[k] = v
		}
		input.Headers = merged
		if input.EvaluationAt.IsZero() {
			input.EvaluationAt = info.StartTime
		}
		if input.EvaluationAt.IsZero() {
			input.EvaluationAt = time.Now()
		}
		return input, nil
	}

	input := billingexpr.RequestInput{}
	if info != nil {
		input.Headers = cloneStringMap(info.RequestHeaders)
		input.EvaluationAt = info.StartTime
	}
	if input.EvaluationAt.IsZero() {
		input.EvaluationAt = time.Now()
	}

	bodyBytes, err := readIncomingBillingExprBody(c, info)
	if err != nil {
		return billingexpr.RequestInput{}, err
	}
	input.Body = bodyBytes
	return input, nil
}

func BuildBillingExprRequestInputFromRequest(request dto.Request, headers map[string]string) (billingexpr.RequestInput, error) {
	input := billingexpr.RequestInput{
		Headers:      cloneStringMap(headers),
		EvaluationAt: time.Now(),
	}
	if request == nil {
		return input, nil
	}

	bodyBytes, err := common.Marshal(request)
	if err != nil {
		return billingexpr.RequestInput{}, err
	}
	input.Body = bodyBytes
	return input, nil
}

func readIncomingBillingExprBody(c *gin.Context, info *relaycommon.RelayInfo) ([]byte, error) {
	if c == nil || c.Request == nil || c.Request.Body == nil {
		return nil, nil
	}
	if info != nil && info.RelayMode == relayconstant.RelayModeImagesEdits && c.Request.MultipartForm != nil {
		// The edit validator already parsed the files and normalized n. Freeze only
		// pricing fields: never re-read uploads or merge arbitrary form parameters.
		if req, ok := info.Request.(*dto.ImageRequest); ok && req != nil {
			return common.Marshal(struct {
				Size         string `json:"size,omitempty"`
				Quality      string `json:"quality,omitempty"`
				N            *uint  `json:"n,omitempty"`
				OutputFormat string `json:"output_format,omitempty"`
			}{req.Size, req.Quality, req.N, c.Request.PostForm.Get("output_format")})
		}
	}
	if !isJSONContentType(c.Request.Header.Get("Content-Type")) {
		return nil, nil
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, err
	}
	return storage.Bytes()
}

func cloneRequestInput(src billingexpr.RequestInput) billingexpr.RequestInput {
	input := billingexpr.RequestInput{
		Headers:      cloneStringMap(src.Headers),
		EvaluationAt: src.EvaluationAt,
	}
	if len(src.Body) > 0 {
		input.Body = append([]byte(nil), src.Body...)
	}
	return input
}

func isJSONContentType(contentType string) bool {
	contentType = strings.ToLower(strings.TrimSpace(contentType))
	return strings.HasPrefix(contentType, "application/json")
}

func cloneStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return map[string]string{}
	}
	dst := make(map[string]string, len(src))
	for key, value := range src {
		if strings.TrimSpace(key) == "" {
			continue
		}
		dst[key] = value
	}
	return dst
}
