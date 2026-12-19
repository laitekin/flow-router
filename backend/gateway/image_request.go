package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
)

func isImageRequestPath(path string) bool {
	return path == "/v1/images/generations" || path == "/v1/images/edits"
}

type imageFormPart struct {
	header         textproto.MIMEHeader
	name, filename string
	data           []byte
}

// Keep uploads as multipart; only the small form fields participate in routing
// and pricing. Never feed binary uploads to the JSON protocol converters.
type imageMultipartRequest struct {
	parts    []imageFormPart
	metadata []byte
}

func parseImageMultipart(path, contentType string, body []byte) (*imageMultipartRequest, error) {
	if !isImageRequestPath(path) || !strings.HasPrefix(strings.ToLower(contentType), "multipart/") {
		return nil, nil
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != "multipart/form-data" || params["boundary"] == "" {
		return nil, fmt.Errorf("invalid image multipart content-type or boundary")
	}
	result := &imageMultipartRequest{}
	fields := map[string]any{}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid image multipart body: %w", err)
		}
		name, filename := part.FormName(), part.FileName()
		data, err := io.ReadAll(part)
		if err != nil {
			return nil, fmt.Errorf("read image multipart part: %w", err)
		}
		result.parts = append(result.parts, imageFormPart{header: part.Header, name: name, filename: filename, data: data})
		if filename != "" {
			continue
		}
		switch name {
		case "model", "size", "resolution", "n", "stream":
			if _, duplicate := fields[name]; duplicate {
				return nil, fmt.Errorf("duplicate image field %q", name)
			}
			if len(data) > 4096 {
				return nil, fmt.Errorf("image field %q is too long", name)
			}
			value := strings.TrimSpace(string(data))
			switch name {
			case "n":
				n, err := strconv.Atoi(value)
				if err != nil || n <= 0 {
					return nil, fmt.Errorf("n must be a positive integer")
				}
				fields[name] = n
			case "stream":
				b, err := strconv.ParseBool(value)
				if err != nil {
					return nil, fmt.Errorf("invalid stream field")
				}
				fields[name] = b
			default:
				fields[name] = value
			}
		}
	}
	if strings.TrimSpace(jsonString(fields["model"])) == "" {
		return nil, fmt.Errorf("image model is required")
	}
	result.metadata, err = json.Marshal(fields)
	return result, err
}

func (form *imageMultipartRequest) rewrite(model string) ([]byte, string, error) {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	// Some editing clients upload a visual annotation as "markup". Preserve it
	// as an additional reference image instead of dropping the user's annotation
	// or treating it as a transparency mask. Non-image markup remains untouched.
	imageParts := 0
	names := make([]string, len(form.parts))
	for i, part := range form.parts {
		name := part.name
		if part.filename != "" && (name == "markup" || name == "markup[]") && strings.HasPrefix(http.DetectContentType(part.data), "image/") {
			name = "image[]"
		}
		names[i] = name
		if part.filename != "" && (name == "image" || strings.HasPrefix(name, "image[")) {
			imageParts++
		}
	}
	for i, part := range form.parts {
		header := make(textproto.MIMEHeader, len(part.header))
		for key, values := range part.header {
			header[key] = append([]string(nil), values...)
		}
		name := names[i]
		if imageParts > 1 && part.filename != "" && name == "image" {
			name = "image[]"
		}
		if name != part.name {
			_, params, err := mime.ParseMediaType(header.Get("Content-Disposition"))
			if err != nil {
				return nil, "", err
			}
			params["name"] = name
			header.Set("Content-Disposition", mime.FormatMediaType("form-data", params))
		}
		target, err := writer.CreatePart(header)
		if err != nil {
			return nil, "", err
		}
		data := part.data
		if part.name == "model" && part.filename == "" {
			data = []byte(model)
		}
		if _, err := target.Write(data); err != nil {
			return nil, "", err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	return buffer.Bytes(), writer.FormDataContentType(), nil
}

// An explicit completed error response can be retried once when enabled by the
// group. A transport timeout/cancel may have produced a billable image already.
func retryableImageResponse(path string, status int, body []byte, transportErr error) bool {
	if !isImageRequestPath(path) || transportErr != nil {
		return false
	}
	var envelope struct {
		Error struct {
			Code string `json:"code"`
			Type string `json:"type"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &envelope) != nil {
		return false
	}
	if status == http.StatusBadRequest && envelope.Error.Code == "upstream_text_reply" {
		return true
	}
	return (status == 502 || status == 503 || status == 504) && (envelope.Error.Type == "upstream_error" || envelope.Error.Type == "server_error")
}
