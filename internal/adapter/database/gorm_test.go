package database

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type logBuffer struct{ strings.Builder }

func (b *logBuffer) Printf(format string, args ...any) {
	_, _ = fmt.Fprintf(&b.Builder, format+"\n", args...)
}

type secretRow struct {
	ID    int    `gorm:"primaryKey"`
	Email string `gorm:"uniqueIndex"`
	Hash  string
}

// Regression: gorm's default logger printed failed statements with their values,
// so a duplicate-email INSERT wrote the new bcrypt hash to the logs at "warn".
func TestGormLogger_FailedStatementsOmitValues(t *testing.T) {
	logs := &logBuffer{}
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "log.db")), &gorm.Config{
		Logger: newGormLogger(logs, "warn"),
	})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&secretRow{}))

	const hash = "$2a$10$secret-hash-that-must-not-be-logged"
	require.NoError(t, db.Create(&secretRow{Email: "a@example.com", Hash: "first"}).Error)
	require.Error(t, db.Create(&secretRow{Email: "a@example.com", Hash: hash}).Error)

	out := logs.String()
	assert.Contains(t, out, "INSERT", "the failed statement is still logged")
	assert.NotContains(t, out, hash)
	assert.NotContains(t, out, "a@example.com")
}

func TestGormLogLevel(t *testing.T) {
	cases := map[string]logger.LogLevel{
		"silent": logger.Silent, "error": logger.Error, "warn": logger.Warn, "info": logger.Info, "": logger.Warn,
	}
	for level, want := range cases {
		assert.Equal(t, want, gormLogLevel(level), level)
	}
}
