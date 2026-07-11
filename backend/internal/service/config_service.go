package service

import (
	_ "embed"
	"encoding/json"
	"fmt"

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
	settingKeyResBase = "res_base_list"
	settingKeyResType = "res_type_list"
)

// ResListsConfig is served as-is to the client. RawMessage keeps the stored JSON
// opaque — the server never needs to understand the per-item shape.
type ResListsConfig struct {
	ResBaseList json.RawMessage `json:"resBaseList"`
	ResTypeList json.RawMessage `json:"resTypeList"`
}

type ConfigService struct {
	settings *repository.SettingRepository
	defaults map[string]json.RawMessage
}

func NewConfigService(settings *repository.SettingRepository) *ConfigService {
	defaults := map[string]json.RawMessage{}
	if err := json.Unmarshal(defaultResListsJSON, &defaults); err != nil {
		// The embedded file ships with the binary; a parse failure is a build-time bug.
		panic(fmt.Sprintf("config: invalid res_lists_default.json: %v", err))
	}
	return &ConfigService{settings: settings, defaults: defaults}
}

// Get returns the resource base/type lists, falling back to the embedded default
// for any key the settings table doesn't have. The default is served read-only and
// is never written back, so the settings table stays the source of truth.
func (s *ConfigService) Get() (ResListsConfig, error) {
	base, err := s.resolve(settingKeyResBase, "resBaseList")
	if err != nil {
		return ResListsConfig{}, err
	}
	typ, err := s.resolve(settingKeyResType, "resTypeList")
	if err != nil {
		return ResListsConfig{}, err
	}
	return ResListsConfig{ResBaseList: base, ResTypeList: typ}, nil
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
