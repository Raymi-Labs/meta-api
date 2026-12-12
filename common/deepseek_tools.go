package common

import "github.com/QuantumNous/new-api/constant"

// DeepSeekToolModel is the routing/billing identity, not a model to send upstream.
func DeepSeekToolModel(path string) string {
	switch path {
	case constant.DeepSeekSearchPath:
		return GetEnvOrDefaultString("DEEPSEEK_WEB_SEARCH_MODEL", "deepseek-web-search")
	case constant.DeepSeekFetchPath:
		return GetEnvOrDefaultString("DEEPSEEK_WEB_FETCH_MODEL", "deepseek-web-fetch")
	}
	return ""
}

func DeepSeekToolPath(model string) string {
	for _, path := range []string{constant.DeepSeekSearchPath, constant.DeepSeekFetchPath} {
		if model == DeepSeekToolModel(path) {
			return path
		}
	}
	return ""
}
