package proxyhandler

import (
	"crypto/rand"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"slices"
	"strings"

	"github.com/deliciousbuding/metapi-go/internal/channelplugin"
	"github.com/deliciousbuding/metapi-go/store"
)

// These handles stay in the host attempt. JS sees only independently copied
// metadata; no byte buffer, file reader or temporary path is serialized.
type directProviderUpload struct {
	files    map[string]*multipart.FileHeader
	metadata []channelplugin.FileReference
	parts    []channelplugin.MultipartPart
	profile  string
}

func directMediaDriverProtocol(direct *store.DirectUpstreamCandidate, path string) string {
	if !strings.HasPrefix(path, "/v1/videos") {
		return ""
	}
	bit, _ := directVideoSelectedEndpoint(direct)
	for _, entry := range direct.Endpoints.Entries() {
		if entry.Protocol == bit {
			return entry.Key
		}
	}
	return ""
}

func hasDirectMultipartDriver(direct *store.DirectUpstreamCandidate, path string) bool {
	if direct == nil || direct.RequestConfig.Provider == nil {
		return false
	}
	protocol := directPluginProtocol(path)
	if strings.HasPrefix(path, "/v1/videos") {
		protocol = directMediaDriverProtocol(direct, path)
	}
	return slices.Contains(direct.RequestConfig.Provider.Protocols, protocol) && channelplugin.SupportsMultipartProtocol(protocol)
}

func directDriverDescriptorBody(descriptor channelplugin.RequestDescriptor, wire *directProviderWire) ([]byte, error) {
	if descriptor.Parts == nil {
		return []byte(descriptor.Body), nil
	}
	if wire.DriverUpload == nil {
		return nil, channelplugin.ErrResult
	}
	body, err := multipartPartsFields(descriptor.Parts, wire.DriverUpload)
	if err != nil {
		return nil, err
	}
	wire.DriverUpload.parts = descriptor.Parts
	return body, nil
}

func multipartDriverFields(values map[string][]string) ([]byte, error) {
	fields := map[string]json.RawMessage{}
	for key, entries := range values {
		if len(entries) == 0 {
			return nil, channelplugin.ErrResult
		}
		if len(entries) == 1 {
			fields[key], _ = json.Marshal(entries[0])
			// Stream is a protocol control, not an arbitrary form string.
			if key == "stream" && (entries[0] == "false" || entries[0] == "true") {
				fields[key] = json.RawMessage(entries[0])
			}
		} else {
			if key == "model" || key == "stream" {
				return nil, channelplugin.ErrResult
			}
			fields[key], _ = json.Marshal(entries)
		}
	}
	return json.Marshal(fields)
}

func prepareDirectProviderUpload(r *http.Request, direct *store.DirectUpstreamCandidate, model string) (*directProviderUpload, []byte, error) {
	if r.MultipartForm == nil || validateMultipartForm(r.MultipartForm) != nil || len(r.MultipartForm.Value["model"]) != 1 {
		return nil, nil, channelplugin.ErrResult
	}
	values := make(map[string][]string, len(r.MultipartForm.Value))
	for key, entries := range r.MultipartForm.Value {
		values[key] = slices.Clone(entries)
	}
	overrides, err := directMultipartOverrides(model, direct.ParamOverride)
	if err != nil {
		return nil, nil, err
	}
	for key, value := range overrides {
		values[key] = []string{value}
	}
	body, err := multipartDriverFields(values)
	if err != nil || len(body) > channelplugin.MaxInputBytes {
		return nil, nil, channelplugin.ErrResult
	}
	upload := &directProviderUpload{files: map[string]*multipart.FileHeader{}}
	keys := make([]string, 0, len(r.MultipartForm.File))
	for key := range r.MultipartForm.File {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		if _, exists := values[key]; exists || strings.EqualFold(key, "model") || strings.EqualFold(key, "stream") {
			return nil, nil, channelplugin.ErrResult
		}
		for _, file := range r.MultipartForm.File[key] {
			if file == nil {
				return nil, nil, channelplugin.ErrResult
			}
			ref := "file_" + rand.Text()
			copy := *file
			copy.Header = textproto.MIMEHeader(http.Header(file.Header).Clone())
			upload.files[ref] = &copy
			upload.metadata = append(upload.metadata, channelplugin.FileReference{Ref: ref, Field: key, Filename: file.Filename, MIMEType: file.Header.Get("Content-Type"), Size: file.Size})
		}
	}
	return upload, body, nil
}

func multipartPartsFields(parts []channelplugin.MultipartPart, upload *directProviderUpload) ([]byte, error) {
	values := map[string][]string{}
	for _, part := range parts {
		if part.Value != nil {
			values[part.Field] = append(values[part.Field], *part.Value)
			continue
		}
		if upload.files[part.FileRef] == nil || strings.EqualFold(part.Field, "model") || strings.EqualFold(part.Field, "stream") {
			return nil, channelplugin.ErrResult
		}
	}
	for _, part := range parts {
		if part.FileRef != "" && len(values[part.Field]) != 0 {
			return nil, channelplugin.ErrResult
		}
	}
	return multipartDriverFields(values)
}
