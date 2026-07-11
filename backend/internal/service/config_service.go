package service

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"lsdb-go/backend/internal/repository"
)

// res_lists_default.json seeds the settings table on first run (and self-heals a
// missing key). Its shape is {"resBaseList": [...], "resTypeList": [...]}; each
// list is stored verbatim under its settings key so the API is a JSON passthrough.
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

// Get returns the resource base/type lists, seeding any missing key from the
// embedded default so a fresh (or partially populated) DB self-heals.
func (s *ConfigService) Get() (ResListsConfig, error) {
	base, err := s.ensure(settingKeyResBase, "resBaseList")
	if err != nil {
		return ResListsConfig{}, err
	}
	typ, err := s.ensure(settingKeyResType, "resTypeList")
	if err != nil {
		return ResListsConfig{}, err
	}
	return ResListsConfig{ResBaseList: base, ResTypeList: typ}, nil
}

// ensure returns the JSON stored under key, seeding it from the default identified
// by defaultKey when the row is absent.
func (s *ConfigService) ensure(key, defaultKey string) (json.RawMessage, error) {
	value, found, err := s.settings.Get(key)
	if err != nil {
		return nil, err
	}
	if found {
		return json.RawMessage(value), nil
	}
	seed, ok := s.defaults[defaultKey]
	if !ok {
		seed = json.RawMessage("[]")
	}
	if err := s.settings.Set(key, string(seed)); err != nil {
		return nil, err
	}
	return seed, nil
}
