package service

import (
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "golang.org/x/image/webp"
)

type imageConfigDecoder func(r io.Reader) (image.Config, string, error)

type imageSizeEntry struct {
	width     int
	height    int
	modTime   time.Time
	size      int64
	checkedAt time.Time
}

// defaultImageSizeRecheckInterval is set to the maximum time.Duration (~292
// years), so a cached dimension is effectively never re-stat'd for the life of
// the process: each file is stat'd and decoded once on first access, then served
// from cache. This keeps list rendering off the filesystem entirely (one stat per
// thumbnail per request is costly on network drives). Trade-off: dimension changes
// on disk are not picked up until the process restarts.
const defaultImageSizeRecheckInterval time.Duration = 1<<63 - 1

type ResourceService struct {
	fileRoot            string
	sizeCache           sync.Map
	decodeConfig        imageConfigDecoder
	sizeRecheckInterval time.Duration
}

func NewResourceService(fileRoot string) *ResourceService {
	return NewResourceServiceWithDecoder(fileRoot, image.DecodeConfig)
}

func NewResourceServiceWithDecoder(fileRoot string, decoder imageConfigDecoder) *ResourceService {
	if decoder == nil {
		decoder = image.DecodeConfig
	}
	return &ResourceService{
		fileRoot:            fileRoot,
		decodeConfig:        decoder,
		sizeRecheckInterval: defaultImageSizeRecheckInterval,
	}
}

func (s *ResourceService) ResolveDir(base, category, subcategory, name string) (string, error) {
	return s.resolve(base, category, subcategory, name)
}

func (s *ResourceService) Resolve(base, category, subcategory, name, filename string) (string, error) {
	if strings.TrimSpace(filename) == "" {
		return "", errors.New("filename is required")
	}
	return s.resolve(base, category, subcategory, name, filename)
}

func (s *ResourceService) resolve(parts ...string) (string, error) {
	joined := []string{s.fileRoot}
	for _, p := range parts {
		p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
		if p == "" {
			continue
		}
		if hasParentSegment(p) || strings.HasPrefix(p, "/") {
			return "", errors.New("unsafe path")
		}
		joined = append(joined, p)
	}
	rootAbs, err := filepath.Abs(s.fileRoot)
	if err != nil {
		return "", err
	}
	pathAbs, err := filepath.Abs(filepath.Join(joined...))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(rootAbs, pathAbs)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", errors.New("unsafe path")
	}
	return pathAbs, nil
}

// hasParentSegment reports whether any "/"-separated segment of p is exactly
// "..". A plain substring check would also reject legitimate names that merely
// contain consecutive dots, e.g. "when-the-cats-away...-327703.jpg".
func hasParentSegment(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func (s *ResourceService) ResolveForRequest(base, category, subcategory, name, filename string, force bool) (string, error) {
	path, err := s.Resolve(base, category, subcategory, name, filename)
	if err != nil {
		return "", err
	}
	if !FileExists(path) && force {
		fallback, err := s.Resolve("", "", "", "", "image-not-found.jpg")
		if err == nil && FileExists(fallback) {
			return fallback, nil
		}
	}
	return path, nil
}

func (s *ResourceService) ImageSize(base, category, subcategory, name, filename string) (int, int) {
	path, err := s.Resolve(base, category, subcategory, name, filename)
	if err != nil {
		return 0, 0
	}
	return s.imageSizeForPath(path)
}

func (s *ResourceService) imageSizeForPath(path string) (int, int) {
	now := time.Now()
	if raw, ok := s.sizeCache.Load(path); ok {
		entry := raw.(imageSizeEntry)
		// Fast path: a recently validated entry is trusted without touching
		// the filesystem, bounding staleness to sizeRecheckInterval.
		if s.sizeRecheckInterval > 0 && now.Sub(entry.checkedAt) < s.sizeRecheckInterval {
			return entry.width, entry.height
		}
		// Past the window: re-validate cheaply against mod time + size.
		if st, err := os.Stat(path); err == nil && !st.IsDir() &&
			entry.modTime.Equal(st.ModTime()) && entry.size == st.Size() {
			entry.checkedAt = now
			s.sizeCache.Store(path, entry)
			return entry.width, entry.height
		}
	}

	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		s.sizeCache.Delete(path)
		return 0, 0
	}

	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()

	width, height := 0, 0
	if cfg, _, err := s.decodeConfig(f); err == nil {
		width, height = cfg.Width, cfg.Height
	} else {
		// Not a format the registered decoders know. Scraped files are sometimes
		// AVIF/HEIC saved under a .jpg name, so try the ISO BMFF container.
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return 0, 0
		}
		width, height, err = isoBMFFImageSize(f)
		if err != nil {
			return 0, 0
		}
	}

	s.sizeCache.Store(path, imageSizeEntry{
		width:     width,
		height:    height,
		modTime:   st.ModTime(),
		size:      st.Size(),
		checkedAt: now,
	})
	return width, height
}

func (s *ResourceService) URL(base, category, subcategory, name, filename string, force bool) string {
	q := url.Values{}
	if force {
		q.Set("force", "true")
	}
	q.Set("base", base)
	if category != "" {
		q.Set("category", category)
	}
	if subcategory != "" {
		q.Set("subcategory", subcategory)
	}
	if name != "" {
		q.Set("name", name)
	}
	q.Set("filename", filename)
	return "/api/resource?" + q.Encode()
}

func FileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}