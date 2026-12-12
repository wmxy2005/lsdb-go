package service

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"strings"

	"lsdb-go/backend/internal/config"
	"lsdb-go/backend/internal/repository"
)

// res_lists_default.json provides the resource base/type lists served when the
// settings table has no stored value. It is a read-only fallback — the default is
// never imported into the DB, so the settings table stays the source of truth.
// Its shape is {"resBaseList": [...], "resTypeList": [...]}; each list is stored
// verbatim under its settings key so the API is a JSON passthrough.
//
//go:embed res_lists_default.json
var defaultResListsJSON []byte

const (
	settingKeyResBase    = "res_base_list"
	settingKeyResType    = "res_type_list"
	settingKeyItemsMatch = "items_match_list"
)

// ClientConfig is the single DTO served at GET /api/config — it lists every
// config value exposed to the frontend, whether DB-backed (res lists) or
// env-backed (cmdSkipAuth). Add a new exposed field here and set it in Get().
type ClientConfig struct {
	ResBaseList json.RawMessage `json:"resBaseList"`
	ResTypeList json.RawMessage `json:"resTypeList"`
	// CmdSkipAuth mirrors LSDB_CMD_SKIP_AUTH so the frontend can hide the
	// tool/speedtest/transfer menus when those endpoints require authentication.
	CmdSkipAuth bool `json:"cmdSkipAuth"`
}

func (s *ConfigService) SaveItemsMatchPaths(paths []string) ([]string, error) {
	if paths == nil {
		return nil, ErrInvalidMatchRequest
	}
	normalized := []string{}
	seen := map[string]bool{}
	for _, root := range paths {
		root = strings.TrimSpace(root)
		if root == "" || strings.ContainsRune(root, '\x00') {
			return nil, ErrInvalidMatchRequest
		}
		root = filepath.Clean(root)
		absolute, err := filepath.Abs(root)
		if err != nil {
			return nil, ErrInvalidMatchRequest
		}
		key := strings.ToLower(absolute)
		if !seen[key] {
			normalized = append(normalized, root)
			seen[key] = true
		}
	}
	value, err := json.Marshal(normalized)
	if err != nil {
		return nil, err
	}
	if err := s.settings.Set(settingKeyItemsMatch, string(value)); err != nil {
		return nil, err
	}
	return normalized, nil
}

// ItemsMatchPaths is server-only configuration: absolute filesystem paths must
// not be included in the public client config. Missing or malformed values
// disable matched videos without preventing an item from being viewed.
func (s *ConfigService) ItemsMatchPaths() ([]string, error) {
	value, found, err := s.settings.Get(settingKeyItemsMatch)
	if err != nil {
		return nil, err
	}
	paths := []string{}
	if !found {
		return paths, nil
	}
	if err := json.Unmarshal([]byte(value), &paths); err != nil {
		log.Printf("config: invalid %s: %v", settingKeyItemsMatch, err)
		return []string{}, nil
	}
	return paths, nil
}

type ConfigService struct {
	settings *repository.SettingRepository
	defaults map[string]json.RawMessage
	cfg      config.Config
}

func NewConfigService(settings *repository.SettingRepository, cfg config.Config) *ConfigService {
	defaults := map[string]json.RawMessage{}
	if err := json.Unmarshal(defaultResListsJSON, &defaults); err != nil {
		// The embedded file ships with the binary; a parse failure is a build-time bug.
		panic(fmt.Sprintf("config: invalid res_lists_default.json: %v", err))
	}
	return &ConfigService{settings: settings, defaults: defaults, cfg: cfg}
}

// Get assembles the client config from both sources: DB-backed res lists
// (falling back to the embedded default) and env-backed flags from cfg.
func (s *ConfigService) Get() (ClientConfig, error) {
	base, err := s.resolve(settingKeyResBase, "resBaseList")
	if err != nil {
		return ClientConfig{}, err
	}
	typ, err := s.resolve(settingKeyResType, "resTypeList")
	if err != nil {
		return ClientConfig{}, err
	}
	return ClientConfig{ResBaseList: base, ResTypeList: typ, CmdSkipAuth: s.cfg.CmdSkipAuth}, nil
}

// Save persists the DB-backed config (the res lists) via SettingRepository.Set.
// Env-backed values like cmdSkipAuth are immutable at runtime and are not saved.
// No HTTP route calls this yet — it is the single home for the write path,
// co-located with Get, for when a config-editing UI is added later.
func (s *ConfigService) Save(resBase, resType json.RawMessage) error {
	if len(resBase) > 0 {
		if err := s.settings.Set(settingKeyResBase, string(resBase)); err != nil {
			return err
		}
	}
	if len(resType) > 0 {
		if err := s.settings.Set(settingKeyResType, string(resType)); err != nil {
			return err
		}
	}
	return nil
}

// resolve returns the JSON stored under key, or the embedded default identified by
// defaultKey when the row is absent. It never persists the default.
func (s *ConfigService) resolve(key, defaultKey string) (json.RawMessage, error) {
	value, found, err := s.settings.Get(key)
	if err != nil {
		return nil, err
	}
	if found {
		return json.RawMessage(value), nil
	}
	if seed, ok := s.defaults[defaultKey]; ok {
		return seed, nil
	}
	return json.RawMessage("[]"), nil
}
