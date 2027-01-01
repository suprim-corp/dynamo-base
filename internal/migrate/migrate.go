// Package migrate loads and compares declarative collection migrations.
package migrate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
)

type Migration struct {
	Format     int         `json:"format"`
	Version    int64       `json:"version"`
	Name       string      `json:"name"`
	Operations []Operation `json:"operations"`
}
type Operation struct {
	Action     string          `json:"action"`
	Collection json.RawMessage `json:"collection,omitempty"`
	ID         string          `json:"id,omitempty"`
}
type File struct {
	Migration Migration
	Path      string
	Checksum  string
}
type Change struct {
	Collection  string
	Kind        string
	Destructive bool
	Detail      string
}

var filenameRE = regexp.MustCompile(`^([0-9]+)_([a-z0-9]+(?:-[a-z0-9]+)*)\.json$`)
var slugRE = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func Parse(data []byte) (Migration, error) {
	var m Migration
	if err := strictDecode(data, &m, []string{"version", "name", "operations"}); err != nil {
		return m, err
	}
	if err := Validate(m); err != nil {
		return m, err
	}
	return m, nil
}
func Validate(m Migration) error {
	if m.Format != 1 {
		return fmt.Errorf("unsupported migration format %d", m.Format)
	}
	if m.Version <= 0 {
		return errors.New("migration version must be positive")
	}
	if !slugRE.MatchString(m.Name) {
		return errors.New("migration name must be a lowercase slug")
	}
	if len(m.Operations) == 0 {
		return errors.New("migration operations must not be empty")
	}
	for i, o := range m.Operations {
		switch o.Action {
		case "create", "update":
			if len(bytes.TrimSpace(o.Collection)) == 0 || !json.Valid(o.Collection) {
				return fmt.Errorf("operation %d: collection is required", i)
			}
			var collection map[string]any
			if err := strictDecode(o.Collection, &collection, nil); err != nil {
				return fmt.Errorf("operation %d: invalid collection: %w", i, err)
			}
			if collection == nil {
				return fmt.Errorf("operation %d: collection must be an object", i)
			}
			if stringValue(collection["id"]) == "" && stringValue(collection["name"]) == "" {
				return fmt.Errorf("operation %d: collection requires id or name", i)
			}
			if _, err := CanonicalSchema(o.Collection); err != nil {
				return fmt.Errorf("operation %d: %w", i, err)
			}
		case "delete":
			if !slugRE.MatchString(o.ID) {
				return fmt.Errorf("operation %d: invalid id", i)
			}
		default:
			return fmt.Errorf("operation %d: invalid action %q", i, o.Action)
		}
	}
	return nil
}
func LoadFile(path string) (File, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return File{}, e
	}
	base := filepath.Base(path)
	mm := filenameRE.FindStringSubmatch(base)
	if mm == nil {
		return File{}, fmt.Errorf("invalid migration filename %q", base)
	}
	v, e := strconv.ParseInt(mm[1], 10, 64)
	if e != nil || v <= 0 {
		return File{}, errors.New("invalid migration version")
	}
	m, e := Parse(b)
	if e != nil {
		return File{}, e
	}
	if m.Version != v || m.Name != mm[2] {
		return File{}, errors.New("filename and migration metadata disagree")
	}
	checksum, e := ChecksumBytes(b)
	if e != nil {
		return File{}, e
	}
	return File{Migration: m, Path: path, Checksum: checksum}, nil
}
func LoadDir(dir string) ([]File, error) {
	es, e := os.ReadDir(dir)
	if e != nil {
		return nil, e
	}
	var out []File
	seen := map[int64]string{}
	for _, x := range es {
		if x.IsDir() || filepath.Ext(x.Name()) != ".json" {
			continue
		}
		f, e := LoadFile(filepath.Join(dir, x.Name()))
		if e != nil {
			return nil, e
		}
		if old, ok := seen[f.Migration.Version]; ok {
			return nil, fmt.Errorf("duplicate migration version %d (%s and %s)", f.Migration.Version, old, x.Name())
		}
		seen[f.Migration.Version] = x.Name()
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Migration.Version < out[j].Migration.Version })
	return out, nil
}
func ChecksumBytes(data []byte) (string, error) {
	canonical, err := CanonicalSchema(data)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(canonical)
	return hex.EncodeToString(h[:]), nil
}

func Checksum(data []byte) string {
	checksum, _ := ChecksumBytes(data)
	return checksum
}
func DiffSchemas(oldData, newData []byte) ([]Change, error) {
	var old, new map[string]any
	if err := strictDecode(oldData, &old, nil); err != nil {
		return nil, err
	}
	if err := strictDecode(newData, &new, nil); err != nil {
		return nil, err
	}
	var out []Change
	for k := range old {
		if _, ok := new[k]; !ok {
			out = append(out, Change{Collection: k, Kind: "removed", Destructive: true, Detail: "collection removed"})
		}
	}
	for k := range new {
		if _, ok := old[k]; !ok {
			out = append(out, Change{Collection: k, Kind: "added", Detail: "collection added"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Collection < out[j].Collection })
	return out, nil
}
func DestructiveChanges(c []Change) []Change {
	out := make([]Change, 0)
	for _, x := range c {
		if x.Destructive {
			out = append(out, x)
		}
	}
	return out
}
