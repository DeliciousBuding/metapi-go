package proxyhandler

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"

	"github.com/deliciousbuding/metapi-go/internal/channelplugin"
	"github.com/deliciousbuding/metapi-go/internal/requestoverride"
)

func expandDirectUploadJSON(ctx context.Context, raw json.RawMessage, upload *directProviderUpload, depth int, total *int64) (json.RawMessage, error) {
	if depth > 64 || ctx.Err() != nil {
		return nil, channelplugin.ErrResult
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, channelplugin.ErrResult
	}
	switch trimmed[0] {
	case '{':
		var object map[string]json.RawMessage
		if requestoverride.Decode(raw, &object) != nil {
			return nil, channelplugin.ErrResult
		}
		if _, exists := object["__fileRef"]; exists {
			for key := range object {
				if !slices.Contains([]string{"__fileRef", "encoding", "mimeType", "maxBytes"}, key) {
					return nil, channelplugin.ErrResult
				}
			}
			var placeholder struct {
				Ref      string `json:"__fileRef"`
				Encoding string `json:"encoding"`
				MIMEType string `json:"mimeType,omitempty"`
				MaxBytes int64  `json:"maxBytes,omitempty"`
			}
			if requestoverride.Decode(raw, &placeholder) != nil || placeholder.MaxBytes < 0 || placeholder.Encoding != "base64" && placeholder.Encoding != "dataUrl" {
				return nil, channelplugin.ErrResult
			}
			file := upload.files[placeholder.Ref]
			if file == nil || placeholder.MaxBytes > 0 && file.Size > placeholder.MaxBytes || validateDirectUploadFile(ctx, upload.profile, file) != nil {
				return nil, channelplugin.ErrResult
			}
			*total += file.Size
			if *total > int64(providerUploadLimit()) {
				return nil, channelplugin.ErrResult
			}
			reader, err := file.Open()
			if err != nil {
				return nil, channelplugin.ErrResult
			}
			body, readErr := io.ReadAll(io.LimitReader(uploadContextReader{ctx, reader}, file.Size+1))
			_ = reader.Close()
			if readErr != nil || int64(len(body)) != file.Size {
				return nil, channelplugin.ErrResult
			}
			value := base64.StdEncoding.EncodeToString(body)
			if placeholder.Encoding == "dataUrl" {
				typeName := placeholder.MIMEType
				if typeName == "" {
					typeName = file.Header.Get("Content-Type")
				}
				if isDirectNativeVideoProfile(upload.profile) && (typeName == "" || typeName == "application/octet-stream") {
					typeName = http.DetectContentType(body)
				}
				if typeName == "" {
					typeName = "application/octet-stream"
				}
				parsed, _, err := mime.ParseMediaType(typeName)
				if err != nil || strings.ContainsAny(typeName, "\r\n\x00") {
					return nil, channelplugin.ErrResult
				}
				if isDirectNativeVideoProfile(upload.profile) && !slices.Contains([]string{"image/png", "image/jpeg", "image/webp", "image/gif"}, parsed) {
					return nil, channelplugin.ErrResult
				}
				value = "data:" + typeName + ";base64," + value
			}
			return json.Marshal(value)
		}
		for key, value := range object {
			next, err := expandDirectUploadJSON(ctx, value, upload, depth+1, total)
			if err != nil {
				return nil, err
			}
			object[key] = next
		}
		return json.Marshal(object)
	case '[':
		var array []json.RawMessage
		if json.Unmarshal(raw, &array) != nil {
			return nil, channelplugin.ErrResult
		}
		for index, value := range array {
			next, err := expandDirectUploadJSON(ctx, value, upload, depth+1, total)
			if err != nil {
				return nil, err
			}
			array[index] = next
		}
		return json.Marshal(array)
	default:
		if !json.Valid(raw) {
			return nil, channelplugin.ErrResult
		}
		return slices.Clone(raw), nil
	}
}
