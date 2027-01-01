package api

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

func (s *Server) decodeRecordBody(r *http.Request, col map[string]any) (map[string]any, []core.FileUpload, error) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err == nil && strings.EqualFold(mediaType, "multipart/form-data") {
		return decodeMultipartRecord(r, col)
	}
	body, err := decodeBody(r)
	return body, nil, err
}

func decodeMultipartRecord(r *http.Request, col map[string]any) (map[string]any, []core.FileUpload, error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, nil, err
	}
	fields := map[string]core.FieldDef{}
	for _, f := range core.SchemaFields(col) {
		fields[f.Name] = f
	}
	values := map[string][]string{}
	var uploads []core.FileUpload
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		name := part.FormName()
		if name == "" {
			_ = part.Close()
			continue
		}
		base, modifier := splitFormFieldKey(name)
		field, known := fields[base]
		_, dispParams, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		rawFilename, hasFilename := dispParams["filename"]
		if hasFilename && rawFilename == "" {
			// Browsers submit an unchosen file input as a part with an empty
			// filename parameter. Treat it as a no-op instead of clearing the
			// field (an explicit empty text part still clears it).
			_ = part.Close()
			continue
		}
		if hasFilename && rawFilename != "" {
			filename := part.FileName()
			if filename == "" {
				filename = rawFilename
			}
			if !known || field.Type != "file" {
				_ = part.Close()
				return nil, nil, validationError(name, "Unknown or invalid field.")
			}
			if modifier == "subtract" {
				_ = part.Close()
				return nil, nil, validationError(name, "Cannot upload files with a subtract modifier.")
			}
			maxSize := core.FileFieldMaxSize(field)
			limit := maxSize
			if limit < math.MaxInt64 {
				limit++
			}
			data, readErr := io.ReadAll(io.LimitReader(part, limit))
			_ = part.Close()
			if readErr != nil {
				return nil, nil, readErr
			}
			uploads = append(uploads, core.FileUpload{
				Field:    name,
				Filename: filename,
				Data:     data,
			})
			continue
		}
		data, readErr := io.ReadAll(part)
		_ = part.Close()
		if readErr != nil {
			return nil, nil, readErr
		}
		values[name] = append(values[name], string(data))
	}
	return multipartValuesToBody(fields, values), uploads, nil
}

func splitFormFieldKey(key string) (base, modifier string) {
	if strings.HasPrefix(key, "+") && len(key) > 1 {
		return key[1:], "prepend"
	}
	if strings.HasSuffix(key, "+") && len(key) > 1 {
		return key[:len(key)-1], "append"
	}
	if strings.HasSuffix(key, "-") && len(key) > 1 {
		return key[:len(key)-1], "subtract"
	}
	return key, ""
}

func validationError(field, message string) error {
	return &core.ValidationError{Fields: map[string]string{field: message}}
}

func stringSliceAny(list []string) []any {
	out := make([]any, len(list))
	for i, v := range list {
		out[i] = v
	}
	return out
}

func multipartValuesToBody(fields map[string]core.FieldDef, values map[string][]string) map[string]any {
	body := make(map[string]any, len(values))
	for key, list := range values {
		if len(list) == 0 {
			body[key] = ""
			continue
		}
		if len(list) > 1 {
			body[key] = stringSliceAny(list)
			continue
		}
		raw := list[0]
		base, _ := splitFormFieldKey(key)
		f, known := fields[base]
		if !known {
			body[key] = raw
			continue
		}
		if raw == "" {
			switch f.Type {
			case "number", "select", "relation", "json", "date":
				body[key] = nil
				continue
			}
		}
		switch f.Type {
		case "number":
			var number json.Number
			if err := json.Unmarshal([]byte(raw), &number); err == nil {
				body[key] = number
			} else {
				body[key] = raw
			}
		case "bool":
			if b, err := strconv.ParseBool(raw); err == nil {
				body[key] = b
			} else {
				body[key] = raw
			}
		case "json":
			var v any
			dec := json.NewDecoder(strings.NewReader(raw))
			dec.UseNumber()
			if err := dec.Decode(&v); err == nil {
				body[key] = v
			} else {
				body[key] = raw
			}
		default:
			body[key] = raw
		}
	}
	return body
}
