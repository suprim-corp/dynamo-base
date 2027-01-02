package migrate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

func CanonicalSchema(data []byte) ([]byte, error) {
	var v any
	if err := strictDecode(data, &v, nil); err != nil {
		return nil, err
	}
	return canonical(v)
}

func canonical(v any) ([]byte, error) {
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b bytes.Buffer
		b.WriteByte('{')
		for i, k := range keys {
			if i > 0 {
				b.WriteByte(',')
			}
			kb, _ := json.Marshal(k)
			b.Write(kb)
			b.WriteByte(':')
			z, e := canonical(x[k])
			if e != nil {
				return nil, e
			}
			b.Write(z)
		}
		b.WriteByte('}')
		return b.Bytes(), nil
	case []any:
		var b bytes.Buffer
		b.WriteByte('[')
		for i, y := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			z, e := canonical(y)
			if e != nil {
				return nil, e
			}
			b.Write(z)
		}
		b.WriteByte(']')
		return b.Bytes(), nil
	default:
		return json.Marshal(x)
	}
}

func strictDecode(data []byte, out any, fields []string) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := decodeValue(dec, fields, out); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("trailing JSON data")
	}
	return nil
}

func decodeValue(dec *json.Decoder, fields []string, out any) error {
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	if err := validateJSON(raw, fields); err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

func validateJSON(raw []byte, top []string) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := validateToken(d, top, true); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("trailing JSON data")
	}
	return nil
}

func validateToken(d *json.Decoder, fields []string, root bool) error {
	t, err := d.Token()
	if err != nil {
		return err
	}
	switch x := t.(type) {
	case json.Number:
		if strings.ContainsAny(string(x), ".eE") {
			return errors.New("non-integer number")
		}
	case json.Delim:
		switch x {
		case '{':
			seen := make(map[string]struct{})
			for d.More() {
				key, err := d.Token()
				if err != nil {
					return err
				}
				name, ok := key.(string)
				if !ok {
					return errors.New("invalid object key")
				}
				if _, ok := seen[name]; ok {
					return fmt.Errorf("duplicate key %q", name)
				}
				seen[name] = struct{}{}
				if root && fields != nil {
					known := false
					for _, f := range fields {
						if name == f {
							known = true
							break
						}
					}
					if !known {
						return fmt.Errorf("unknown field %q", name)
					}
				}
				if err := validateToken(d, nil, false); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		case '[':
			for d.More() {
				if err := validateToken(d, nil, false); err != nil {
					return err
				}
			}
			_, err = d.Token()
			return err
		}
	}
	return nil
}
