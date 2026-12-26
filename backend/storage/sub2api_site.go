package storage

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

// Sub2APISite 你自己运营的 sub2api（不是上游渠道）。只有一行，ID 固定为 1。
type Sub2APISite struct {
	ID             uint      `gorm:"primaryKey" json:"-"`
	BaseURL        string    `gorm:"size:512;not null" json:"base_url"`
	AdminKeyCipher string    `gorm:"size:1024;not null" json:"-"`
	CreditPrice    float64   `gorm:"not null;default:1" json:"-"` // 卖给用户的 1 美元额度收多少元
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

func (Sub2APISite) TableName() string { return "sub2api_sites" }

// PlazaVendor 模型广场里厂商的展示设置；没有记录的厂商用默认名称，排在后面。
type PlazaVendor struct {
	Key       string    `gorm:"column:vendor;primaryKey;size:64" json:"key"`
	Label     string    `gorm:"size:64;not null;default:''" json:"label"`
	Position  int       `gorm:"not null;default:0" json:"position"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (PlazaVendor) TableName() string { return "plaza_vendors" }

const sub2APISiteID = 1

type Sub2APISites struct{ db *gorm.DB }

func NewSub2APISites(db *gorm.DB) *Sub2APISites { return &Sub2APISites{db: db} }

// Get 还没有配置时返回 nil, nil。
func (r *Sub2APISites) Get() (*Sub2APISite, error) {
	var site Sub2APISite
	err := r.db.First(&site, sub2APISiteID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &site, nil
}

func (r *Sub2APISites) Save(site *Sub2APISite) error {
	site.ID = sub2APISiteID
	return r.db.Save(site).Error
}

func (r *Sub2APISites) Delete() error {
	return r.db.Delete(&Sub2APISite{}, sub2APISiteID).Error
}

func (r *Sub2APISites) Vendors() ([]PlazaVendor, error) {
	var list []PlazaVendor
	return list, r.db.Order("position ASC, vendor ASC").Find(&list).Error
}

// ReplaceVendors 整表替换：传入的顺序就是展示顺序。
func (r *Sub2APISites) ReplaceVendors(list []PlazaVendor) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("1 = 1").Delete(&PlazaVendor{}).Error; err != nil {
			return err
		}
		if len(list) == 0 {
			return nil
		}
		for i := range list {
			list[i].Position = i
		}
		return tx.Create(&list).Error
	})
}
