package proxyhandler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"slices"
	"strings"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/internal/channelplugin"
	"github.com/deliciousbuding/metapi-go/internal/requestoverride"
)

type uploadBodyWriter struct {
	bytes.Buffer
	limit int
}

func (w *uploadBodyWriter) Write(body []byte) (int, error) {
	if len(body) > w.limit-w.Len() {
		return 0, channelplugin.ErrResult
	}
	return w.Buffer.Write(body)
}

type uploadContextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r uploadContextReader) Read(body []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(body)
}

func providerUploadLimit() int {
	limit := config.DefaultRequestBodyLimit
	if cfg := config.GetSafe(); cfg != nil && cfg.RequestBodyLimit > 0 {
		limit = cfg.RequestBodyLimit
	}
	return limit
}

// Final serialization happens after all semantic operations/budget checks.
// Multipart fields stay extensible; immutable file refs can only resolve to
// this request's handles. No plugin or wire hook observes inline file bytes.
func finalizeDirectProviderUpload(ctx context.Context, wire *directProviderWire) (string, error) {
	upload := wire.DriverUpload
	if upload == nil {
		return "", nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if upload.parts == nil {
		body, err := expandDirectUploadJSON(ctx, wire.Body, upload, 0, new(int64))
		if err != nil || len(body) > providerUploadLimit() {
			return "", channelplugin.ErrResult
		}
		wire.Body = body
		wire.Headers.Set("Content-Type", "application/json")
		return "application/json", nil
	}
	var fields map[string]json.RawMessage
	if requestoverride.Decode(wire.Body, &fields) != nil {
		return "", channelplugin.ErrResult
	}
	values := map[string][]string{}
	for key, value := range fields {
		var single string
		var repeated []string
		if len(value) > 0 && value[0] == '"' && json.Unmarshal(value, &single) == nil {
			values[key] = []string{single}
		} else if len(value) > 0 && value[0] == '[' && json.Unmarshal(value, &repeated) == nil && repeated != nil {
			values[key] = repeated
		} else {
			values[key] = []string{string(value)}
		}
	}
	// Body operations may add/replace fields, never convert a file into a field.
	for _, part := range upload.parts {
		if part.FileRef != "" && len(values[part.Field]) > 0 {
			return "", channelplugin.ErrResult
		}
	}
	form := &multipart.Form{Value: values, File: map[string][]*multipart.FileHeader{}}
	for _, part := range upload.parts {
		if part.FileRef != "" {
			if upload.files[part.FileRef] == nil {
				return "", channelplugin.ErrResult
			}
			form.File[part.Field] = append(form.File[part.Field], upload.files[part.FileRef])
		}
	}
	if validateMultipartForm(form) != nil {
		return "", channelplugin.ErrResult
	}
	buffer := &uploadBodyWriter{limit: providerUploadLimit()}
	writer := multipart.NewWriter(buffer)
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		for _, value := range values[key] {
			if err := writer.WriteField(key, value); err != nil {
				return "", err
			}
		}
	}
	total := int64(0)
	for _, part := range upload.parts {
		if part.FileRef == "" {
			continue
		}
		file := upload.files[part.FileRef]
		if file == nil {
			return "", channelplugin.ErrResult
		}
		if err := validateDirectUploadFile(ctx, upload.profile, file); err != nil {
			return "", err
		}
		total += file.Size
		if total > int64(providerUploadLimit()) {
			return "", channelplugin.ErrResult
		}
		header := textproto.MIMEHeader(http.Header(file.Header).Clone())
		header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": part.Field, "filename": file.Filename}))
		output, err := writer.CreatePart(header)
		if err != nil {
			return "", err
		}
		reader, err := file.Open()
		if err != nil {
			return "", channelplugin.ErrResult
		}
		copied, copyErr := io.Copy(output, io.LimitReader(uploadContextReader{ctx, reader}, file.Size+1))
		_ = reader.Close()
		if copyErr != nil || copied != file.Size {
			return "", channelplugin.ErrResult
		}
	}
	if err := writer.Close(); err != nil {
		return "", err
	}
	wire.Body = buffer.Bytes()
	wire.Headers.Set("Content-Type", writer.FormDataContentType())
	return writer.FormDataContentType(), nil
}

func validateDirectUploadFile(ctx context.Context, profile string, file *multipart.FileHeader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !isDirectNativeVideoProfile(profile) {
		return nil
	}
	if file.Size <= 0 || file.Size > 4<<20 {
		return channelplugin.ErrResult
	}
	typeName, _, _ := mime.ParseMediaType(file.Header.Get("Content-Type"))
	if typeName == "" || typeName == "application/octet-stream" {
		reader, err := file.Open()
		if err != nil {
			return channelplugin.ErrResult
		}
		var header [512]byte
		n, _ := reader.Read(header[:])
		_ = reader.Close()
		typeName = http.DetectContentType(header[:n])
	}
	if !slices.Contains([]string{"image/png", "image/jpeg", "image/webp", "image/gif"}, strings.ToLower(typeName)) {
		return channelplugin.ErrResult
	}
	return nil
}
