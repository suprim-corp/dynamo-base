package core

import (
	"fmt"
)

// FileUpload is one uploaded file part from a multipart record request.
type FileUpload struct {
	Field    string
	Filename string
	Data     []byte
}

type pendingFile struct {
	Field       string
	StoredName  string
	ContentType string
	Data        []byte
}

type preparedFiles struct {
	Body    map[string]any
	Values  map[string]any
	Pending []pendingFile
	Old     map[string][]string
	New     map[string][]string
}

// prepareRecordFiles validates uploaded files and computes final file field
// values before the record is written. It returns the body with file keys
// removed, values to assign to the record, pending uploads, and old/new name
// sets for object cleanup.
func prepareRecordFiles(col, existing, body map[string]any, uploads []FileUpload, creating bool) (*preparedFiles, error) {
	fileFields := map[string]FieldDef{}
	for _, f := range collectionFields(col) {
		if f.Type == "file" {
			fileFields[f.Name] = f
		}
	}
	out := &preparedFiles{
		Body:   cloneMap(body),
		Values: map[string]any{},
		Old:    map[string][]string{},
		New:    map[string][]string{},
	}
	verr := newValidationError()

	type group struct {
		normal, prepend, appendN []FileUpload
	}
	groups := map[string]*group{}
	usedNames := map[string]bool{}
	for _, up := range uploads {
		base, modifier := splitFileKey(up.Field)
		f, ok := fileFields[base]
		if !ok {
			verr.add(up.Field, "Unknown or invalid field.")
			continue
		}
		if modifier == "subtract" {
			verr.add(up.Field, "Cannot upload files with a subtract modifier.")
			continue
		}
		contentType, msg := validateUpload(f, up)
		if msg != "" {
			verr.add(base, msg)
			continue
		}
		g := groups[base]
		if g == nil {
			g = &group{}
			groups[base] = g
		}
		up.Filename = storedFilename(up.Filename, usedNames)
		out.Pending = append(out.Pending, pendingFile{
			Field: base, StoredName: up.Filename, ContentType: contentType, Data: up.Data,
		})
		switch modifier {
		case "prepend":
			g.prepend = append(g.prepend, up)
		case "append":
			g.appendN = append(g.appendN, up)
		default:
			g.normal = append(g.normal, up)
		}
	}

	oldByField := map[string][]string{}
	for name := range fileFields {
		if existing != nil {
			oldByField[name] = fileValues(existing, name)
		}
		out.Old[name] = oldByField[name]
	}

	bodyVals := map[string]map[string][]string{}
	for key, raw := range body {
		base, modifier := splitFileKey(key)
		if _, ok := fileFields[base]; !ok {
			continue
		}
		delete(out.Body, key)
		names, ok := parseFileNames(raw)
		if !ok {
			verr.add(key, "Must be a string or an array of strings.")
			continue
		}
		oldSet := fileNameSet(oldByField[base])
		for _, name := range names {
			if creating || !oldSet[name] {
				verr.add(key, "Invalid new files.")
				break
			}
		}
		if bodyVals[base] == nil {
			bodyVals[base] = map[string][]string{}
		}
		bodyVals[base][modifier] = names
	}

	for name, f := range fileFields {
		g := groups[name]
		bv := bodyVals[name]
		final := append([]string(nil), oldByField[name]...)

		if bv != nil {
			if vals, ok := bv[""]; ok {
				final = append([]string(nil), vals...)
			}
		}
		if g != nil && len(g.normal) > 0 {
			normalNames := make([]string, 0, len(g.normal))
			for _, up := range g.normal {
				normalNames = append(normalNames, up.Filename)
			}
			if bv != nil {
				if vals, ok := bv[""]; ok {
					final = appendUniqueStrings(vals, normalNames...)
				} else {
					final = normalNames
				}
			} else {
				final = normalNames
			}
		}

		var remove []string
		if bv != nil {
			remove = append(remove, bv["subtract"]...)
		}
		final = subtractNames(final, remove)

		var appendNames []string
		if g != nil {
			for _, up := range g.appendN {
				appendNames = append(appendNames, up.Filename)
			}
		}
		if bv != nil {
			appendNames = append(appendNames, bv["append"]...)
		}
		final = appendUniqueStrings(final, appendNames...)

		var prependNames []string
		if g != nil {
			for _, up := range g.prepend {
				prependNames = append(prependNames, up.Filename)
			}
		}
		if bv != nil {
			prependNames = append(prependNames, bv["prepend"]...)
		}
		if len(prependNames) > 0 {
			final = appendUniqueStrings(prependNames, final...)
		}

		maxSelect := fileMaxSelect(f)
		if len(final) > maxSelect {
			verr.add(name, fmt.Sprintf("The maximum allowed files is %d.", maxSelect))
			continue
		}
		out.New[name] = final
		if maxSelect <= 1 {
			if len(final) == 0 {
				out.Values[name] = ""
			} else {
				out.Values[name] = final[0]
			}
		} else {
			vals := make([]any, len(final))
			for i, n := range final {
				vals[i] = n
			}
			out.Values[name] = vals
		}
	}

	if !verr.empty() {
		return nil, verr
	}
	return out, nil
}
