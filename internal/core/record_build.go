package core

import (
	"fmt"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// buildRecord applies body values to a fresh (creating) or existing record,
// validating schema fields and hashing passwords.
func buildRecord(col map[string]any, existing, body map[string]any, creating bool) (map[string]any, error) {
	return buildRecordWithFiles(col, existing, body, creating, nil)
}

func buildRecordWithFiles(col map[string]any, existing, body map[string]any, creating bool, fileValues map[string]any) (map[string]any, error) {
	if body == nil {
		body = map[string]any{}
	}
	fields := collectionFields(col)
	byName := make(map[string]FieldDef, len(fields))
	for _, f := range fields {
		byName[f.Name] = f
	}
	auth := collectionIsAuth(col)

	rec := make(map[string]any)
	for k, v := range existing {
		rec[k] = v
	}
	if creating {
		rec["collectionId"] = collectionID(col)
		rec["collectionName"] = collectionName(col)
	}

	verr := newValidationError()
	rotateTokenKey := false

	if pw, ok := body["password"].(string); ok {
		if pc, has := body["passwordConfirm"]; has {
			pcs, isStr := pc.(string)
			if !isStr || pcs != pw {
				verr.add("passwordConfirm", "Doesn't match the password field.")
			}
		}
	}

	for key, raw := range body {
		if key == "passwordConfirm" || key == "expand" {
			continue
		}
		if key == "id" {
			if !creating {
				continue
			}
			s, ok := raw.(string)
			if !ok || s == "" {
				if raw != nil {
					verr.add("id", "Invalid id.")
				}
				continue
			}
			idDef, _ := byName["id"]
			if !validID(idDef, s) {
				verr.add("id", "Invalid id format.")
				continue
			}
			rec["id"] = s
			continue
		}
		if key == "created" || key == "updated" || key == "collectionId" || key == "collectionName" {
			continue
		}

		fieldKey := key
		modifier := ""
		switch {
		case strings.HasPrefix(key, "+") && len(key) > 1:
			fieldKey, modifier = key[1:], "prepend"
		case strings.HasSuffix(key, "+") && len(key) > 1:
			fieldKey, modifier = key[:len(key)-1], "append"
		case strings.HasSuffix(key, "-") && len(key) > 1:
			fieldKey, modifier = key[:len(key)-1], "subtract"
		}
		f, ok := byName[fieldKey]
		if !ok {
			verr.add(key, "Unknown or invalid field.")
			continue
		}
		if modifier != "" && f.Type != "relation" {
			verr.add(key, "Unknown or invalid field.")
			continue
		}
		if raw == nil {
			if f.Type == "relation" && f.MinSelect > 0 {
				verr.add(key, fmt.Sprintf("Must select at least %d records.", f.MinSelect))
				continue
			}
			delete(rec, fieldKey)
			continue
		}

		switch f.Type {
		case "autodate":
			// managed by the server
			continue
		case "password":
			s, ok := raw.(string)
			if !ok {
				verr.add(key, "Must be a string.")
				continue
			}
			if s == "" {
				if creating {
					delete(rec, key)
				}
				continue
			}
			minLen := f.Min
			if minLen <= 0 {
				minLen = defaultPasswordMinLength
			}
			maxLen := f.Max
			if maxLen <= 0 {
				maxLen = 71
			}
			if len(s) < minLen {
				verr.add(key, fmt.Sprintf("Must be at least %d characters.", minLen))
				continue
			}
			if len(s) > maxLen {
				verr.add(key, fmt.Sprintf("Must be at most %d characters.", maxLen))
				continue
			}
			cost := f.Cost
			if cost < bcrypt.MinCost || cost > bcrypt.MaxCost {
				cost = bcrypt.DefaultCost
			}
			hash, err := bcrypt.GenerateFromPassword([]byte(s), cost)
			if err != nil {
				return nil, err
			}
			rec[key] = string(hash)
			if !creating {
				rotateTokenKey = true
			}
		case "text", "email", "url", "editor":
			s, ok := raw.(string)
			if !ok {
				verr.add(key, "Must be a string.")
				continue
			}
			if f.Type == "email" && s != "" && !emailPattern.MatchString(s) {
				verr.add(key, "Must be a valid email address.")
				continue
			}
			if f.Min > 0 && s != "" && len(s) < f.Min {
				verr.add(key, fmt.Sprintf("Must be at least %d characters.", f.Min))
				continue
			}
			if f.Max > 0 && len(s) > f.Max {
				verr.add(key, fmt.Sprintf("Must be at most %d characters.", f.Max))
				continue
			}
			rec[key] = s
		case "number":
			n, ok := toJSONNumber(raw)
			if !ok {
				verr.add(key, "Must be a number.")
				continue
			}
			rec[key] = n
		case "bool":
			b, ok := raw.(bool)
			if !ok {
				verr.add(key, "Must be a boolean.")
				continue
			}
			rec[key] = b
		case "date":
			s, ok := raw.(string)
			if !ok {
				verr.add(key, "Must be a valid date string.")
				continue
			}
			if s == "" {
				delete(rec, key)
				continue
			}
			norm, err := normalizeDate(s)
			if err != nil {
				verr.add(key, "Must be a valid date.")
				continue
			}
			rec[key] = norm
		case "select":
			if s, ok := raw.(string); ok {
				rec[key] = s
				continue
			}
			vals, ok := toStringSlice(raw)
			if !ok {
				verr.add(key, "Must be a string or an array of strings.")
				continue
			}
			rec[key] = vals
		case "relation":
			val, msg := buildRelationValue(f, rec[fieldKey], raw, modifier)
			if msg != "" {
				verr.add(key, msg)
				continue
			}
			rec[fieldKey] = val
		case "file":
			vals, ok := toStringSlice(raw)
			if !ok {
				verr.add(key, "Must be a string or an array of strings.")
				continue
			}
			rec[key] = vals
		default:
			rec[key] = raw
		}
	}

	for name, value := range fileValues {
		rec[name] = value
	}

	if !creating && strVal(existing, "email") != strVal(rec, "email") {
		rotateTokenKey = true
		if _, ok := body["verified"]; !ok {
			rec["verified"] = false
		}
	}

	now := nowString()
	for _, f := range fields {
		if f.Type != "autodate" {
			continue
		}
		if creating && f.OnCreate {
			rec[f.Name] = now
		}
		if !creating && f.OnUpdate {
			rec[f.Name] = now
		}
	}

	if creating {
		if strVal(rec, "id") == "" {
			rec["id"] = genID()
		}
		rec["created"] = now
		rec["updated"] = now
	} else {
		rec["id"] = strVal(existing, "id")
		rec["created"] = strVal(existing, "created")
		rec["updated"] = now
	}

	if auth && creating {
		if strVal(rec, "tokenKey") == "" {
			rec["tokenKey"] = genTokenKey()
		}
		if _, ok := rec["verified"]; !ok {
			rec["verified"] = false
		}
		if _, ok := rec["emailVisibility"]; !ok {
			rec["emailVisibility"] = false
		}
	}
	if !creating && rotateTokenKey {
		// password and email changes revoke previously issued auth tokens
		rec["tokenKey"] = genTokenKey()
	}

	for _, f := range fields {
		if !f.Required || f.Type == "autodate" {
			continue
		}
		if isBlank(rec[f.Name]) {
			verr.add(f.Name, "Cannot be blank.")
		}
	}

	if !verr.empty() {
		return nil, verr
	}
	return rec, nil
}
