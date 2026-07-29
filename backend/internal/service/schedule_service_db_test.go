package service

import (
	"lsdb-go/backend/internal/model"
	"lsdb-go/backend/internal/repository"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openScheduleTestDB(path string) (*gorm.DB, error) {
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, err
	}
	if err := db.AutoMigrate(&model.CmdSchedule{}); err != nil {
		return nil, err
	}
	return db, nil
}

func newScheduleTestRepo(db *gorm.DB) *repository.CmdScheduleRepository {
	return repository.NewCmdScheduleRepository(db)
}
