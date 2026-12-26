package storage

import (
	"time"

	"gorm.io/gorm"
)

const (
	Sub2APIChangePending  = "pending"  // 正在写入；一直停在这里说明中途断了
	Sub2APIChangeApplied  = "applied"  // 全部写入
	Sub2APIChangePartial  = "partial"  // 只写入了一部分
	Sub2APIChangeFailed   = "failed"   // 一项都没写进去
	Sub2APIChangeReverted = "reverted" // 已撤销
)

// Sub2APIChange 对 sub2api 的一次修改。写入之前先落库，原来的值都在 GroupsJSON 里。
type Sub2APIChange struct {
	ID         uint      `gorm:"primaryKey"`
	Status     string    `gorm:"size:16;not null;index"`
	SiteURL    string    `gorm:"size:512;not null"`
	GroupsJSON string    `gorm:"type:text;not null"`
	Error      string    `gorm:"type:text"`
	RevertsID  *uint     `gorm:"index"` // 这次修改是在撤销哪一次
	CreatedAt  time.Time `gorm:"index"`
	UpdatedAt  time.Time
}

func (Sub2APIChange) TableName() string { return "sub2api_changes" }

type Sub2APIChanges struct{ db *gorm.DB }

func NewSub2APIChanges(db *gorm.DB) *Sub2APIChanges { return &Sub2APIChanges{db: db} }

func (r *Sub2APIChanges) Save(change *Sub2APIChange) error { return r.db.Save(change).Error }

func (r *Sub2APIChanges) Find(id uint) (*Sub2APIChange, error) {
	var change Sub2APIChange
	if err := r.db.First(&change, id).Error; err != nil {
		return nil, err
	}
	return &change, nil
}

func (r *Sub2APIChanges) Recent(limit int) ([]Sub2APIChange, error) {
	var list []Sub2APIChange
	return list, r.db.Order("id DESC").Limit(limit).Find(&list).Error
}
