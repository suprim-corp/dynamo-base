package core

// finalizeBuiltRecord applies server-managed fields and validates required fields.
func finalizeBuiltRecord(fields []FieldDef, rec, existing, body map[string]any, creating, auth, rotateTokenKey bool, verr *ValidationError) (map[string]any, error) {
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
