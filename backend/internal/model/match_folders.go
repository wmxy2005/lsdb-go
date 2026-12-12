package model

import (
	"encoding/json"
	"errors"
	"path"
	"strings"
)

var ErrInvalidMatchFolders = errors.New("matchFolders must be an array of safe relative folder paths")

// MatchFoldersField distinguishes omitted matches from an explicit empty list.
type MatchFoldersField struct {
	Present bool
	Values  []string
}

func (f *MatchFoldersField) UnmarshalJSON(data []byte) error {
	var values []string
	if err := json.Unmarshal(data, &values); err != nil || values == nil {
		return ErrInvalidMatchFolders
	}
	normalized, err := (MatchFoldersField{Present: true, Values: values}).Normalize()
	if err != nil {
		return err
	}
	*f = normalized
	return nil
}

// Normalize validates paths without consulting the filesystem: removable disks
// and network shares may be unavailable when their associations are edited.
func (f MatchFoldersField) Normalize() (MatchFoldersField, error) {
	if !f.Present {
		return f, nil
	}
	values := []string{}
	seen := map[string]bool{}
	for _, value := range f.Values {
		value = strings.ReplaceAll(strings.TrimSpace(value), "\\", "/")
		if value == "" || strings.HasPrefix(value, "/") || strings.ContainsAny(value, ":\x00") {
			return MatchFoldersField{}, ErrInvalidMatchFolders
		}
		for _, segment := range strings.Split(value, "/") {
			if segment == ".." {
				return MatchFoldersField{}, ErrInvalidMatchFolders
			}
		}
		value = path.Clean(value)
		if value == "." {
			return MatchFoldersField{}, ErrInvalidMatchFolders
		}
		if !seen[value] {
			values = append(values, value)
			seen[value] = true
		}
	}
	return MatchFoldersField{Present: true, Values: values}, nil
}
