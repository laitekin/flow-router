package storage

import (
	"time"

	"gorm.io/gorm"
)

// Sub2APIUserChange 从这里对 sub2api 用户做的一次修改。只记做了什么，用户资料本身不存。
type Sub2APIUserChange struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	SiteURL   string    `gorm:"size:512;not null;index" json:"-"`
	Action    string    `gorm:"size:32;not null" json:"action"`
	UserID    int64     `gorm:"not null;default:0;index" json:"user_id"` // 批量操作和自定义字段为 0
	UserEmail string    `gorm:"size:255;not null;default:''" json:"user_email"`
	Detail    string    `gorm:"type:text" json:"-"` // []plaza.UserChangeLine
	Error     string    `gorm:"type:text" json:"error,omitempty"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
}

func (Sub2APIUserChange) TableName() string { return "sub2api_user_changes" }

type Sub2APIUserChanges struct{ db *gorm.DB }

func NewSub2APIUserChanges(db *gorm.DB) *Sub2APIUserChanges { return &Sub2APIUserChanges{db: db} }

func (r *Sub2APIUserChanges) Add(change *Sub2APIUserChange) error { return r.db.Create(change).Error }

// List 从新到旧。userID 为 0 时列全部；beforeID 大于 0 时只列更早的。
func (r *Sub2APIUserChanges) List(siteURL string, userID int64, beforeID uint, limit int) ([]Sub2APIUserChange, error) {
	q := r.db.Where("site_url = ?", siteURL)
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	if beforeID > 0 {
		q = q.Where("id < ?", beforeID)
	}
	var list []Sub2APIUserChange
	return list, q.Order("id DESC").Limit(limit).Find(&list).Error
}
