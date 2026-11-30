package hailuo

import (
	"encoding/base64"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	"github.com/gin-gonic/gin"
)

const maxMiniMaxBodyBytes = 64 << 20
const maxH3ReferenceImages = 9

// Keep the decoded client request for this adapter attempt. Do not change the
// reusable body (other mapped channels may need the original representation).
func (a *TaskAdaptor) requestFields(c *gin.Context) (map[string]any, error) {
	if a.input != nil {
		return a.input, nil
	}
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, err
	}
	if storage.Size() > maxMiniMaxBodyBytes {
		return nil, fmt.Errorf("MiniMax video requests must not exceed 64 MiB")
	}
	var raw map[string]any
	switch c.ContentType() {
	case gin.MIMEJSON, gin.MIMEPOSTForm:
		if err := common.UnmarshalBodyReusable(c, &raw); err != nil || raw == nil {
			return nil, fmt.Errorf("invalid MiniMax video request")
		}
	case gin.MIMEMultipartPOSTForm:
		form, err := common.ParseMultipartFormReusable(c)
		if err != nil {
			return nil, fmt.Errorf("invalid MiniMax video multipart form")
		}
		defer form.RemoveAll()
		raw, err = miniMaxFormFields(form)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("use application/json or multipart/form-data for MiniMax video")
	}
	a.input = raw
	return raw, nil
}

func miniMaxFormFields(form *multipart.Form) (map[string]any, error) {
	raw := make(map[string]any, len(form.Value)+len(form.File))
	for key, values := range form.Value {
		if key == "images" {
			var photos []any
			for _, s := range values {
				photos = append(photos, s)
			}
			raw[key] = photos
			continue
		}
		if len(values) != 1 {
			return nil, fmt.Errorf("duplicate MiniMax video form field")
		}
		s := values[0]
		switch key {
		case "callback_url":
			return nil, fmt.Errorf("MiniMax upload callbacks are not supported")
		case "aigc_watermark", "fast_pretreatment", "prompt_optimizer", "generate_audio":
			v, err := strconv.ParseBool(s)
			if err != nil {
				return nil, fmt.Errorf("invalid boolean video option")
			}
			raw[key] = v
		case "duration", "content", "metadata", "subject_reference", "extra":
			var v any
			if err := common.UnmarshalJsonStr(s, &v); err != nil {
				return nil, fmt.Errorf("invalid %s in MiniMax video form", key)
			}
			raw[key] = v
		case "prompt", "model", "seconds", "size", "resolution", "ratio", "aspect_ratio", "input_reference", "image", "first_frame_image", "last_frame_image":
			raw[key] = s
		default:
			return nil, fmt.Errorf("unsupported MiniMax upload field")
		}
	}
	encodedBytes := 0
	for key, files := range form.File {
		if key != "input_reference" && key != "image" && key != "images" {
			return nil, fmt.Errorf("upload reference photos as input_reference, image or images")
		}
		if _, dup := raw[key]; dup || len(files) == 0 || len(files) > maxH3ReferenceImages || (key != "images" && len(files) != 1) {
			return nil, fmt.Errorf("invalid or duplicate MiniMax photo upload")
		}
		var photos []any
		for _, file := range files {
			if file.Size <= 0 || file.Size > taskcommon.MaxInlinePhotoBytes {
				return nil, fmt.Errorf("photo upload must be non-empty and at most 20 MiB")
			}
			encodedBytes += base64.StdEncoding.EncodedLen(int(file.Size))
			if encodedBytes > maxMiniMaxBodyBytes {
				return nil, fmt.Errorf("encoded MiniMax photo uploads exceed 64 MiB; use image URLs or smaller photos")
			}
			s, err := uploadedPhoto(file)
			if err != nil {
				return nil, err
			}
			photos = append(photos, s)
		}
		if key == "images" {
			raw[key] = photos
		} else {
			raw[key] = photos[0]
		}
	}
	return raw, nil
}

func uploadedPhoto(file *multipart.FileHeader) (string, error) {
	f, err := file.Open()
	if err != nil {
		return "", fmt.Errorf("could not open uploaded photo")
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, taskcommon.MaxInlinePhotoBytes+1))
	if err != nil || int64(len(b)) != file.Size {
		return "", fmt.Errorf("incomplete photo upload")
	}
	mime := http.DetectContentType(b)
	cfg, err := taskcommon.ValidatePhotoBytes(b, mime)
	if err != nil {
		return "", err
	}
	if err := miniMaxPhotoDimensions(cfg, true); err != nil {
		return "", err
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}
