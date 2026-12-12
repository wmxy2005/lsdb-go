package service

import (
	"errors"

	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
)

var (
	ErrItemRenameInvalidName   = errors.New("item name is required")
	ErrItemRenameSourceMissing = errors.New("item source folder does not exist")
	ErrItemRenameTargetExists  = errors.New("item target folder already exists")
	ErrInvalidReferenceID      = model.ErrInvalidReferenceID
	ErrInvalidMatchFolders     = model.ErrInvalidMatchFolders
	ErrReferenceItemNotFound   = repository.ErrReferenceItemNotFound
	ErrReferenceSelfTarget     = repository.ErrReferenceSelfTarget
)
