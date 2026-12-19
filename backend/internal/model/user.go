package model

import "time"

// User 是单用户占位（M1 不登录，固定 id=1）。
type User struct {
	ID           uint64    `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Username     string    `gorm:"column:username;size:64;not null;default:local;uniqueIndex:uk_users_username" json:"username"`
	Email        *string   `gorm:"column:email;size:190" json:"email"`
	PasswordHash *string   `gorm:"column:password_hash;size:255" json:"-"`
	DisplayName  *string   `gorm:"column:display_name;size:64" json:"display_name"`
	CreatedAt    time.Time `gorm:"column:created_at;type:datetime(3);not null" json:"created_at"`
	UpdatedAt    time.Time `gorm:"column:updated_at;type:datetime(3);not null" json:"updated_at"`
}

// TableName 返回表名。
func (User) TableName() string { return "users" }

// Platform 是平台字典。enabled 只表示适配器是否实现，不是同步开关。
type Platform struct {
	ID             uint16    `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	Code           string    `gorm:"column:code;size:32;not null;uniqueIndex:uk_platforms_code" json:"code"`
	Name           string    `gorm:"column:name;size:64;not null" json:"name"`
	HomeURL        *string   `gorm:"column:home_url;size:255" json:"home_url"`
	ChatURLPattern *string   `gorm:"column:chat_url_pattern;size:255" json:"chat_url_pattern"`
	Enabled        bool      `gorm:"column:enabled;not null;default:1" json:"enabled"`
	SortOrder      int       `gorm:"column:sort_order;not null;default:0" json:"sort_order"`
	CreatedAt      time.Time `gorm:"column:created_at;type:datetime(3);not null" json:"created_at"`
	UpdatedAt      time.Time `gorm:"column:updated_at;type:datetime(3);not null" json:"updated_at"`
}

// TableName 返回表名。
func (Platform) TableName() string { return "platforms" }
