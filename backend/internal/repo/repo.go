// Package repo 数据访问层：业务层通过 Repo 访问数据库，不直接拼接 GORM 查询。
package repo

import "gorm.io/gorm"

// Repos 数据访问层容器。
type Repos struct {
	User *UserRepo
}

// New 构造数据访问层容器。
func New(db *gorm.DB) *Repos {
	return &Repos{
		User: NewUserRepo(db),
	}
}
