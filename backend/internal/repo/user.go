package repo

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"github.com/zuishuaicc/go-agent/internal/model"
)

// ErrUserAlreadyExists 用户名或邮箱已存在。
var ErrUserAlreadyExists = errors.New("user already exists")

// UserRepo 用户数据访问。
type UserRepo struct {
	db *gorm.DB
}

// NewUserRepo 构造用户 Repo。
func NewUserRepo(db *gorm.DB) *UserRepo {
	return &UserRepo{db: db}
}

// GetByID 按主键查询用户；不存在时返回 gorm.ErrRecordNotFound。
func (r *UserRepo) GetByID(ctx context.Context, id int64) (*model.User, error) {
	var user model.User
	if err := r.db.WithContext(ctx).First(&user, id).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

// GetByUsername 按用户名查询用户。
func (r *UserRepo) GetByUsername(ctx context.Context, username string) (*model.User, error) {
	var user model.User
	if err := r.db.WithContext(ctx).Where("username = ?", username).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

// GetByEmail 按邮箱查询用户。
func (r *UserRepo) GetByEmail(ctx context.Context, email string) (*model.User, error) {
	var user model.User
	if err := r.db.WithContext(ctx).Where("email = ?", email).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

// Create 创建用户。
func (r *UserRepo) Create(ctx context.Context, user *model.User) error {
	return r.db.WithContext(ctx).Create(user).Error
}

// ExistsBy 判断用户名或邮箱是否已存在。
func (r *UserRepo) ExistsBy(ctx context.Context, username, email string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&model.User{}).
		Where("username = ? OR email = ?", username, email).
		Count(&count).Error
	return count > 0, err
}

// CreateFirstOrUser 原子创建用户：首个注册用户授予 admin，其余为 user。
// 通过表级排他锁串行化注册，避免并发注册时出现多个 admin。
func (r *UserRepo) CreateFirstOrUser(ctx context.Context, user *model.User) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("LOCK TABLE users IN EXCLUSIVE MODE").Error; err != nil {
			return err
		}
		var exists int64
		if err := tx.Model(&model.User{}).
			Where("username = ? OR email = ?", user.Username, user.Email).
			Count(&exists).Error; err != nil {
			return err
		}
		if exists > 0 {
			return ErrUserAlreadyExists
		}
		var total int64
		if err := tx.Model(&model.User{}).Count(&total).Error; err != nil {
			return err
		}
		if total == 0 {
			user.Role = "admin"
		} else {
			user.Role = "user"
		}
		return tx.Create(user).Error
	})
}
