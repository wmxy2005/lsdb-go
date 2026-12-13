package model

// MatchFolderMetadata is collected by the server, never accepted from clients.
type MatchFolderMetadata struct {
	FilesInside *int64  `json:"filesInside"`
	ModifiedAt  *string `json:"modifiedAt"`
}

func (m MatchFolderMetadata) Valid() bool { return m.FilesInside != nil && m.ModifiedAt != nil }

func (m MatchFolderMetadata) Fields() map[string]any {
	return map[string]any{"files_inside": m.FilesInside, "folder_modified_at": m.ModifiedAt}
}
