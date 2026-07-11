package service

import (
	"encoding/json"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"
)

func newConfigTestService(t *testing.T) (*ConfigService, *repository.SettingRepository) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.Setting{}); err != nil {
		t.Fatal(err)
	}
	repo := repository.NewSettingRepository(db)
	return NewConfigService(repo), repo
}

func TestConfigServiceGetReturnsDefaultsWithoutPersisting(t *testing.T) {
	svc, repo := newConfigTestService(t)

	cfg, err := svc.Get()
	if err != nil {
		t.Fatal(err)
	}

	var base []map[string]any
	if err := json.Unmarshal(cfg.ResBaseList, &base); err != nil {
		t.Fatalf("resBaseList is not a JSON array: %v", err)
	}
	if len(base) == 0 {
		t.Fatal("resBaseList default empty")
	}
	var typ []map[string]any
	if err := json.Unmarshal(cfg.ResTypeList, &typ); err != nil {
		t.Fatalf("resTypeList is not a JSON array: %v", err)
	}
	if len(typ) == 0 {
		t.Fatal("resTypeList default empty")
	}

	// The default is served read-only; it must not be imported into the settings table.
	if _, found, err := repo.Get(settingKeyResBase); err != nil || found {
		t.Fatalf("resBaseList default should not be persisted: found=%v err=%v", found, err)
	}
	if _, found, err := repo.Get(settingKeyResType); err != nil || found {
		t.Fatalf("resTypeList default should not be persisted: found=%v err=%v", found, err)
	}
}

func TestConfigServiceGetPrefersStoredValue(t *testing.T) {
	svc, repo := newConfigTestService(t)

	stored := `[{"name":"x","label":"X"}]`
	if err := repo.Set(settingKeyResType, stored); err != nil {
		t.Fatal(err)
	}

	cfg, err := svc.Get()
	if err != nil {
		t.Fatal(err)
	}
	if string(cfg.ResTypeList) != stored {
		t.Fatalf("expected stored value %s, got %s", stored, cfg.ResTypeList)
	}
}
