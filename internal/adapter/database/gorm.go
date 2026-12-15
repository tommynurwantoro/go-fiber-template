package database

import (
	"app/config"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/tommynurwantoro/golog"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

//go:generate mockgen -source=gorm.go -destination=mocks/gorm.go -package=mocks
type DatabaseAdapter interface {
	Ping() error
	GetDB() *gorm.DB
}

type Gorm struct {
	*gorm.DB
	Conf *config.Config `inject:"config"`
}

func (g *Gorm) Startup() error {
	dsn := fmt.Sprintf(
		"host=%s user=%s password=%s dbname=%s port=%d sslmode=%s",
		g.Conf.Database.Host,
		g.Conf.Database.User,
		g.Conf.Database.Password,
		g.Conf.Database.Name,
		g.Conf.Database.Port,
		g.Conf.Database.SSLMode,
	)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger:                 newGormLogger(log.New(os.Stdout, "\r\n", log.LstdFlags), g.Conf.Database.LogLevel),
		SkipDefaultTransaction: true,
		PrepareStmt:            true,
		TranslateError:         true,
	})
	if err != nil {
		golog.Error("Failed to connect to database: %+v", err)
		return err
	}

	sqlDB, errDB := db.DB()
	if errDB != nil {
		golog.Error("Failed to get database instance: %+v", errDB)
		return errDB
	}

	// Config connection pooling
	sqlDB.SetMaxIdleConns(g.Conf.Database.MaxIdleConn)
	sqlDB.SetMaxOpenConns(g.Conf.Database.MaxOpenConn)
	sqlDB.SetConnMaxLifetime(g.Conf.Database.ConnMaxLifetime)

	g.DB = db

	return nil
}

// newGormLogger is gorm's default logger with ParameterizedQueries on. The default
// prints SQL with the values filled in for failed and slow statements (and for
// every statement at "info"), which puts password hashes, emails and token hashes
// in the logs. With it on, logs show the placeholders only.
func newGormLogger(w logger.Writer, level string) logger.Interface {
	return logger.New(w, logger.Config{
		SlowThreshold:        200 * time.Millisecond,
		LogLevel:             gormLogLevel(level),
		ParameterizedQueries: true,
		Colorful:             false,
	})
}

func gormLogLevel(level string) logger.LogLevel {
	switch level {
	case "silent":
		return logger.Silent
	case "error":
		return logger.Error
	case "info":
		return logger.Info
	default:
		return logger.Warn
	}
}

func (g *Gorm) Shutdown() error {
	sqlDB, err := g.DB.DB()
	if err != nil {
		golog.Error("Failed to get database instance: %+v", err)
		return err
	}

	if closeErr := sqlDB.Close(); closeErr != nil {
		golog.Error("Failed to close database connection: %+v", closeErr)
		return closeErr
	}

	return nil
}

func (g *Gorm) Ping() error {
	sqlDB, err := g.DB.DB()
	if err != nil {
		golog.Error("Failed to get database instance: %+v", err)
		return err
	}

	return sqlDB.Ping()
}

func (g *Gorm) GetDB() *gorm.DB {
	return g.DB
}
