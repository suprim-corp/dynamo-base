package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/suprim-corp/dynamo-base/internal/core"
)

// batchRoutes are the record routes a batch request may target, matched on
// "METHOD path" like PocketBase's ValidBatchActions.
var batchRoutes = []struct {
	method string
	re     *regexp.Regexp
	action core.BatchAction
}{
	{http.MethodPut, regexp.MustCompile(`^/api/collections/([^/?]+)/records$`), core.BatchUpsert},
	{http.MethodPost, regexp.MustCompile(`^/api/collections/([^/?]+)/records$`), core.BatchCreate},
	{http.MethodPatch, regexp.MustCompile(`^/api/collections/([^/?]+)/records/([^/?]+)$`), core.BatchUpdate},
	{http.MethodDelete, regexp.MustCompile(`^/api/collections/([^/?]+)/records/([^/?]+)$`), core.BatchDelete},
}

type batchPayload struct {
	Requests []batchPayloadRequest `json:"requests"`
}

type batchPayloadRequest struct {
	Method string            `json:"method"`
	URL    string            `json:"url"`
	Body   map[string]any    `json:"body"`
	Header map[string]string `json:"headers"`
}

// batchPart is one record request of a batch before its collection is known.
type batchPart struct {
	req     core.BatchRequest
	uploads []core.FileUpload
}

// decodeBatch reads a JSON or SDK-style multipart batch body. Multipart
// bodies carry the requests under @jsonPayload and files under
// "requests.N.field" or "requests[N].field".
func decodeBatch(r *http.Request) ([]batchPart, error) {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	var payload batchPayload
	files := map[int][]core.FileUpload{}
	if strings.EqualFold(mediaType, "multipart/form-data") {
		raw, uploads, err := readBatchMultipart(r)
		if err != nil {
			return nil, err
		}
		if err := decodeJSONNumbers(raw, &payload); err != nil {
			return nil, err
		}
		files = uploads
	} else {
		dec := json.NewDecoder(r.Body)
		dec.UseNumber()
		if err := dec.Decode(&payload); err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
	}
	for index := range files {
		if index < 0 || index >= len(payload.Requests) {
			return nil, validationError("requests", "Files reference a missing batch request.")
		}
	}
	parts := make([]batchPart, 0, len(payload.Requests))
	for i, item := range payload.Requests {
		req, err := parseBatchTarget(item)
		if err != nil {
			return nil, &batchItemError{index: i, err: err}
		}
		parts = append(parts, batchPart{req: req, uploads: files[i]})
	}
	return parts, nil
}

func decodeJSONNumbers(raw []byte, into any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(into)
}

func parseBatchTarget(item batchPayloadRequest) (core.BatchRequest, error) {
	u, err := url.Parse(item.URL)
	if err != nil {
		return core.BatchRequest{}, errors.New("invalid url")
	}
	method := strings.ToUpper(item.Method)
	for _, route := range batchRoutes {
		if route.method != method {
			continue
		}
		m := route.re.FindStringSubmatch(u.Path)
		if m == nil {
			continue
		}
		req := core.BatchRequest{Action: route.action, Body: item.Body, Query: u.Query()}
		req.Collection, _ = url.PathUnescape(m[1])
		if len(m) > 2 {
			req.ID, _ = url.PathUnescape(m[2])
		}
		if req.Body == nil {
			req.Body = map[string]any{}
		}
		return req, nil
	}
	return core.BatchRequest{}, errors.New("unknown batch request action")
}

func readBatchMultipart(r *http.Request) ([]byte, map[int][]core.FileUpload, error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, nil, err
	}
	var raw []byte
	files := map[int][]core.FileUpload{}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		name := part.FormName()
		data, readErr := io.ReadAll(part)
		_ = part.Close()
		if readErr != nil {
			return nil, nil, readErr
		}
		if name == "@jsonPayload" {
			raw = data
			continue
		}
		index, field, ok := splitBatchFileKey(name)
		if !ok || part.FileName() == "" {
			continue
		}
		files[index] = append(files[index], core.FileUpload{Field: field, Filename: part.FileName(), Data: data})
	}
	if raw == nil {
		return nil, nil, validationError("@jsonPayload", "Missing batch payload.")
	}
	return raw, files, nil
}

// splitBatchFileKey parses "requests.N.field" and "requests[N].field".
func splitBatchFileKey(key string) (int, string, bool) {
	var rest string
	switch {
	case strings.HasPrefix(key, "requests."):
		rest = strings.TrimPrefix(key, "requests.")
		dot := strings.IndexByte(rest, '.')
		if dot <= 0 {
			return 0, "", false
		}
		n, err := strconv.Atoi(rest[:dot])
		return n, rest[dot+1:], err == nil && dot+1 < len(rest)
	case strings.HasPrefix(key, "requests["):
		rest = strings.TrimPrefix(key, "requests[")
		end := strings.Index(rest, "].")
		if end <= 0 {
			return 0, "", false
		}
		n, err := strconv.Atoi(rest[:end])
		return n, rest[end+2:], err == nil && end+2 < len(rest)
	}
	return 0, "", false
}

// batchItemError is a request of the batch that could not be parsed.
type batchItemError struct {
	index int
	err   error
}

func (e *batchItemError) Error() string { return e.err.Error() }
