package constant

const (
	DeepSeekSearchPath = "/v1/tools/search"
	DeepSeekFetchPath  = "/v1/tools/fetch"
)

func IsDeepSeekToolPath(path string) bool {
	return path == DeepSeekSearchPath || path == DeepSeekFetchPath
}
