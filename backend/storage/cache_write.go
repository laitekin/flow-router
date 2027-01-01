package storage

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 大缓存写的处理状态。
const (
	CacheWritePending   = "pending"   // 建议补，等人处理
	CacheWriteSkipped   = "skipped"   // 自动判断不用补，只留个记录
	CacheWriteCrediting = "crediting" // 正在补；一直停在这里说明结果没确认
	CacheWriteCredited  = "credited"  // 已经补了
	CacheWriteIgnored   = "ignored"   // 人工决定不补
)

// CacheWriteEvent 一次大缓存写入：某个用户的一个请求把大段上下文重新写了一遍缓存。
type CacheWriteEvent struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	SiteURL    string    `gorm:"size:512;not null;uniqueIndex:idx_cache_write_usage" json:"-"`
	UsageID    int64     `gorm:"not null;uniqueIndex:idx_cache_write_usage" json:"usage_id"` // sub2api 的用量记录
	GroupID    int64     `gorm:"not null;default:0" json:"group_id"`
	GroupName  string    `gorm:"size:255;not null;default:''" json:"group_name"`
	UserID     int64     `gorm:"not null;index" json:"user_id"`
	UserEmail  string    `gorm:"size:255;not null;default:''" json:"user_email"`
	Model      string    `gorm:"size:255;not null;default:''" json:"model"`
	OccurredAt time.Time `gorm:"not null;index" json:"occurred_at"`

	WriteTokens    int     `gorm:"not null;default:0" json:"write_tokens"`
	ReadTokens     int     `gorm:"not null;default:0" json:"read_tokens"`
	PreviousTokens int     `gorm:"not null;default:0" json:"previous_tokens"` // 上一次请求时缓存里有多少
	GapSeconds     int     `gorm:"not null;default:0" json:"gap_seconds"`     // 距离上一次请求多久
	LostTokens     int     `gorm:"not null;default:0" json:"lost_tokens"`     // 本来能读到、结果重写的部分
	Charged        float64 `gorm:"not null;default:0" json:"charged"`         // 这次写缓存实际扣了多少
	Suggested      float64 `gorm:"not null;default:0" json:"suggested"`       // 多扣的部分：写入价和读取价的差
	Subscription   bool    `gorm:"not null;default:false" json:"subscription"`

	Verdict   string     `gorm:"size:16;not null" json:"verdict"`
	Status    string     `gorm:"size:16;not null;index" json:"status"`
	Credited  float64    `gorm:"not null;default:0" json:"credited"`
	Error     string     `gorm:"type:text" json:"error,omitempty"`
	HandledAt *time.Time `json:"handled_at,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
}

func (CacheWriteEvent) TableName() string { return "cache_write_events" }

// CacheWriteWatch 盯哪些 sub2api 分组、多大算大。
type CacheWriteWatch struct {
	ID         uint       `gorm:"primaryKey" json:"-"`
	SiteURL    string     `gorm:"size:512;not null;uniqueIndex" json:"-"`
	GroupsJSON string     `gorm:"type:text;not null" json:"-"`
	MinTokens  int        `gorm:"not null" json:"min_tokens"`
	ScannedAt  *time.Time `json:"scanned_at,omitempty"` // 已经看到哪个时间
	Error      string     `gorm:"type:text" json:"error,omitempty"`
}

func (CacheWriteWatch) TableName() string { return "cache_write_watches" }

type CacheWrites struct{ db *gorm.DB }

func NewCacheWrites(db *gorm.DB) *CacheWrites { return &CacheWrites{db: db} }

// Watch 没设置过时返回 nil。
func (r *CacheWrites) Watch(siteURL string) (*CacheWriteWatch, error) {
	var w CacheWriteWatch
	err := r.db.Where("site_url = ?", siteURL).First(&w).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &w, nil
}

func (r *CacheWrites) SaveWatch(w *CacheWriteWatch) error { return r.db.Save(w).Error }

// SetScanned 只写扫描进度，不覆盖同时改的设置。
func (r *CacheWrites) SetScanned(id uint, at *time.Time, message string) error {
	updates := map[string]any{"error": message}
	if at != nil {
		updates["scanned_at"] = *at
	}
	return r.db.Model(&CacheWriteWatch{}).Where("id = ?", id).Updates(updates).Error
}

// AddNew 存下没见过的，返回真正新加的那些。
func (r *CacheWrites) AddNew(events []CacheWriteEvent) ([]CacheWriteEvent, error) {
	var added []CacheWriteEvent
	for i := range events {
		res := r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&events[i])
		if res.Error != nil {
			return added, res.Error
		}
		if res.RowsAffected > 0 {
			added = append(added, events[i])
		}
	}
	return added, nil
}

func (r *CacheWrites) Find(siteURL string, id uint) (*CacheWriteEvent, error) {
	var e CacheWriteEvent
	if err := r.db.Where("site_url = ?", siteURL).First(&e, id).Error; err != nil {
		return nil, err
	}
	return &e, nil
}

func (r *CacheWrites) List(siteURL string, statuses []string, limit int) ([]CacheWriteEvent, error) {
	list := []CacheWriteEvent{}
	return list, r.db.Where("site_url = ? AND status IN ?", siteURL, statuses).
		Order("occurred_at DESC, id DESC").Limit(limit).Find(&list).Error
}

// CacheWriteSummary 还没处理的有多少。
type CacheWriteSummary struct {
	Count    int64   `json:"count"`
	Users    int64   `json:"users"`
	Amount   float64 `json:"amount"`
	LatestID uint    `json:"latest_id"`
}

func (r *CacheWrites) Summary(siteURL string) (CacheWriteSummary, error) {
	var s CacheWriteSummary
	return s, r.db.Model(&CacheWriteEvent{}).
		Select("COUNT(*) AS count, COUNT(DISTINCT user_id) AS users, COALESCE(SUM(suggested), 0) AS amount, COALESCE(MAX(id), 0) AS latest_id").
		Where("site_url = ? AND status IN ?", siteURL, []string{CacheWritePending, CacheWriteCrediting}).Scan(&s).Error
}

// Move 状态还是 from 里的一个时才改，返回改没改成。防止两个人同时处理同一条。
func (r *CacheWrites) Move(id uint, from []string, updates map[string]any) (bool, error) {
	res := r.db.Model(&CacheWriteEvent{}).Where("id = ? AND status IN ?", id, from).Updates(updates)
	return res.RowsAffected > 0, res.Error
}
