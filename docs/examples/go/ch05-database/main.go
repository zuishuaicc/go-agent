// 第 5 章完整可运行示例：GORM + PostgreSQL 的连接、模型映射和 CRUD。
// 先启动 PostgreSQL，再运行：
//
//	go run ./ch05-database
//
// 可用 DATABASE_URL 覆盖默认连接串。
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type DemoUser struct {
	ID           int64     `gorm:"primaryKey" json:"id"`
	Username     string    `gorm:"size:64;uniqueIndex" json:"username"`
	Email        string    `gorm:"size:128;uniqueIndex" json:"email"`
	PasswordHash string    `gorm:"size:256" json:"-"`
	Role         string    `gorm:"size:16;default:user" json:"role"`
	Status       int16     `gorm:"default:1" json:"status"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (DemoUser) TableName() string { return "demo_users" }

func openDB() (*gorm.DB, error) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		dsn = "host=localhost user=nexus password=nexus123 dbname=nexus_agent port=5432 sslmode=disable TimeZone=Asia/Shanghai"
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(10)
	sqlDB.SetMaxIdleConns(2)
	sqlDB.SetConnMaxLifetime(30 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := sqlDB.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return db, nil
}

func main() {
	db, err := openDB()
	if err != nil {
		panic(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 表结构由 SQL 迁移管理（正式项目见 migrations/001_init.up.sql）；这里用幂等 DDL 建演示表。
	const createDemoTable = `
CREATE TABLE IF NOT EXISTS demo_users (
	id            BIGSERIAL PRIMARY KEY,
	username      VARCHAR(64) UNIQUE,
	email         VARCHAR(128) UNIQUE,
	password_hash VARCHAR(256),
	role          VARCHAR(16) DEFAULT 'user',
	status        SMALLINT DEFAULT 1,
	created_at    TIMESTAMPTZ,
	updated_at    TIMESTAMPTZ
)`
	if err := db.WithContext(ctx).Exec(createDemoTable).Error; err != nil {
		panic(err)
	}

	// Create / FirstOrCreate：存在就查，不存在就插入。
	user := DemoUser{
		Username:     "alice",
		Email:        "alice@example.com",
		PasswordHash: "demo-hash-not-a-real-password",
		Role:         "user",
		Status:       1,
	}
	if err := db.WithContext(ctx).
		Where("username = ?", user.Username).
		FirstOrCreate(&user).Error; err != nil {
		panic(err)
	}
	fmt.Printf("upserted: id=%d username=%s email=%s\n", user.ID, user.Username, user.Email)

	// Update：只更新指定列，避免误改密码等敏感字段。
	if err := db.WithContext(ctx).
		Model(&DemoUser{}).
		Where("username = ?", "alice").
		Update("role", "admin").Error; err != nil {
		panic(err)
	}

	// Read：带条件查询。
	var got DemoUser
	if err := db.WithContext(ctx).
		Where("username = ?", "alice").
		First(&got).Error; err != nil {
		panic(err)
	}
	fmt.Printf("found: id=%d username=%s role=%s\n", got.ID, got.Username, got.Role)

	// List：分页查询。
	var list []DemoUser
	if err := db.WithContext(ctx).Order("id ASC").Limit(10).Find(&list).Error; err != nil {
		panic(err)
	}
	fmt.Printf("demo_users count=%d\n", len(list))

	// Delete：按主键删除示例数据。
	if err := db.WithContext(ctx).Delete(&DemoUser{}, got.ID).Error; err != nil {
		panic(err)
	}
	fmt.Println("deleted demo row, done")
}
