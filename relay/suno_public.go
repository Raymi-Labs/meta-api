package relay

import (
	"bytes"
	"encoding/json"

	"github.com/QuantumNous/new-api/common"
)

// Suno returns either an array of songs or a lyrics object. Forward only media
// and display fields, never the task's original error envelope or model mapping.
func publicSunoData(data []byte) []byte {
	type item map[string]json.RawMessage
	project := func(in item) item {
		out := item{}
		for _, key := range []string{"id", "title", "status", "text", "audio_url", "video_url", "image_url", "image_large_url", "created_at"} {
			if v := in[key]; len(v) > 0 && v[0] == '"' {
				out[key] = v
			}
		}
		var meta item
		if common.Unmarshal(in["metadata"], &meta) == nil && meta != nil {
			safe := item{}
			for _, key := range []string{"tags", "prompt", "duration"} {
				if v := meta[key]; len(v) > 0 && (v[0] == '"' || v[0] >= '0' && v[0] <= '9') {
					safe[key] = v
				}
			}
			out["metadata"], _ = common.Marshal(safe)
		}
		return out
	}
	var result any
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("[")) {
		var list []item
		if common.Unmarshal(data, &list) != nil {
			return nil
		}
		for i, entry := range list {
			list[i] = project(entry)
		}
		result = list
	} else {
		var one item
		if common.Unmarshal(data, &one) != nil || one == nil {
			return nil
		}
		result = project(one)
	}
	b, err := common.Marshal(result)
	if err != nil {
		return nil
	}
	return b
}
