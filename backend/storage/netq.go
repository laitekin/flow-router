package storage

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// NetqRequest 一次请求的线路情况。时间都存毫秒数，各种数据库比较起来一致。
type NetqRequest struct {
	ID         string `gorm:"primaryKey;size:32"`
	AtMS       int64  `gorm:"not null;index"`
	EndMS      int64  `gorm:"not null;index"`
	Status     int    `gorm:"not null"`
	Aborted    bool   `gorm:"not null"`
	Bytes      int64  `gorm:"not null"`
	Entry      string `gorm:"size:8;not null"`
	Colo       string `gorm:"size:8;not null;default:''"`
	Country    string `gorm:"size:2;not null;default:''"`
	Province   string `gorm:"size:32;not null;default:''"`
	ISP        string `gorm:"column:isp;size:16;not null;default:''"`
	IP         string `gorm:"size:45;not null"` // 几天后截到网段
	EdgeRTT    float64
	TCPRTT     float64 `gorm:"column:tcp_rtt"`
	TCPMinRTT  float64 `gorm:"column:tcp_min_rtt"`
	TCPJitter  float64 `gorm:"column:tcp_jitter"`
	Segments   int64
	Retrans    int64
	UserID     int64  `gorm:"not null;default:0;index"`
	UserEmail  string `gorm:"size:255;not null;default:''"`
	FirstToken *int64 // sub2api 收到请求到出第一个字的毫秒
	Upstream   *int64 // 其中等上游的毫秒
}

func (NetqRequest) TableName() string { return "netq_requests" }

// NetqCollector 采集器最近一次上报。
type NetqCollector struct {
	Host     string `gorm:"primaryKey;size:128" json:"host"`
	Version  string `gorm:"size:32;not null" json:"version"`
	LastSeen int64  `gorm:"not null" json:"last_seen"`
}

func (NetqCollector) TableName() string { return "netq_collectors" }

type Netq struct{ db *gorm.DB }

func NewNetq(db *gorm.DB) *Netq { return &Netq{db: db} }

// Add 存下没见过的请求。
func (r *Netq) Add(rows []NetqRequest) error {
	if len(rows) == 0 {
		return nil
	}
	return r.db.Clauses(clause.OnConflict{DoNothing: true}).CreateInBatches(&rows, 200).Error
}

func (r *Netq) SeenCollector(c *NetqCollector) error {
	return r.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(c).Error
}

func (r *Netq) Collectors() ([]NetqCollector, error) {
	list := []NetqCollector{}
	return list, r.db.Order("last_seen DESC").Find(&list).Error
}

// Since 某个时间以来的请求，从早到晚。
func (r *Netq) Since(from time.Time) ([]NetqRequest, error) {
	var list []NetqRequest
	return list, r.db.Where("at_ms >= ?", from.UnixMilli()).Order("at_ms ASC").Find(&list).Error
}

// Unmatched 某个时间以来结束、还不知道是谁的请求。
func (r *Netq) Unmatched(from time.Time) ([]NetqRequest, error) {
	var list []NetqRequest
	return list, r.db.Where("end_ms >= ? AND user_id = 0", from.UnixMilli()).Order("end_ms ASC").Find(&list).Error
}

func (r *Netq) SaveMatches(rows []NetqRequest) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		for i := range rows {
			row := &rows[i]
			if err := tx.Model(&NetqRequest{}).Where("id = ?", row.ID).Updates(map[string]any{
				"user_id": row.UserID, "user_email": row.UserEmail, "first_token": row.FirstToken, "upstream": row.Upstream,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// WithFullIP 早于 before、IP 还没截断的请求，每次取一批。
func (r *Netq) WithFullIP(before time.Time, limit int) ([]NetqRequest, error) {
	var list []NetqRequest
	return list, r.db.Select("id", "ip").Where("at_ms < ? AND ip NOT LIKE '%/%' AND ip <> ''", before.UnixMilli()).Limit(limit).Find(&list).Error
}

func (r *Netq) SetIP(id, ip string) error {
	return r.db.Model(&NetqRequest{}).Where("id = ?", id).Update("ip", ip).Error
}

func (r *Netq) DeleteBefore(before time.Time) error {
	return r.db.Where("at_ms < ?", before.UnixMilli()).Delete(&NetqRequest{}).Error
}

// GatewayTiming 网关一次成功请求等上游第一个字等了多久。
type GatewayTiming struct {
	EndedAt      time.Time
	OutputTokens int
	FirstTokenMS int64
}

func (r *Netq) GatewayTimings(from time.Time) ([]GatewayTiming, error) {
	cond, args := usageTimeCond(r.db, &from, nil)
	var list []GatewayTiming
	return list, r.db.Model(&GatewayUsageLog{}).Select("created_at AS ended_at, output_tokens, first_token_ms").
		Where("success = ? AND first_token_ms IS NOT NULL AND output_tokens > 0"+cond, append([]any{true}, args...)...).
		Order("id ASC").Scan(&list).Error
}
