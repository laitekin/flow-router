package storage

import (
	"time"

	"gorm.io/gorm"
)

const (
	CostFromGateway  = "gateway"  // 经过本网关：按网关记录的用量算
	CostFromUpstream = "upstream" // 直连上游渠道：官方原价 × 上游分组倍率
	CostFromRate     = "rate"     // 直连：官方原价 × 固定倍率
)

// Sub2APICostSource 一个 sub2api 账号的成本从哪里算。sub2api 不会返回账号密钥，对应关系要人来指定。
type Sub2APICostSource struct {
	ID           uint      `gorm:"primaryKey" json:"-"`
	SiteURL      string    `gorm:"size:512;not null" json:"-"`
	AccountID    int64     `gorm:"not null;index" json:"account_id"`
	Kind         string    `gorm:"size:16;not null" json:"kind"`
	GatewayKeyID uint      `gorm:"not null;default:0" json:"gateway_key_id,omitempty"`
	ChannelID    uint      `gorm:"not null;default:0" json:"channel_id,omitempty"`
	SourceGroup  string    `gorm:"size:256;not null;default:''" json:"source_group,omitempty"`
	Rate         float64   `gorm:"not null;default:0" json:"rate,omitempty"`
	CreatedAt    time.Time `json:"-"`
}

func (Sub2APICostSource) TableName() string { return "sub2api_cost_sources" }

// Sub2APICosts 利润计算要用的成本数据。
type Sub2APICosts struct{ db *gorm.DB }

func NewSub2APICosts(db *gorm.DB) *Sub2APICosts { return &Sub2APICosts{db: db} }

func (r *Sub2APICosts) Sources(siteURL string) ([]Sub2APICostSource, error) {
	var list []Sub2APICostSource
	return list, r.db.Where("site_url = ?", siteURL).Order("account_id ASC").Find(&list).Error
}

func (r *Sub2APICosts) ReplaceSources(siteURL string, list []Sub2APICostSource) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("site_url = ?", siteURL).Delete(&Sub2APICostSource{}).Error; err != nil {
			return err
		}
		if len(list) == 0 {
			return nil
		}
		for i := range list {
			list[i].ID, list[i].SiteURL = 0, siteURL
		}
		return tx.Create(&list).Error
	})
}

// KeyCost 一个网关密钥在一个模型、一个渠道上的成本。
type KeyCost struct {
	KeyID     uint
	ChannelID uint
	Model     string
	Requests  int64
	ListCost  float64 // 官方原价
	Cost      float64 // 官方原价 × 当时的真实倍率
	Guessed   float64 // Cost 里找不到真实倍率、只能按路由设置估算的部分
}

// KeyCosts 真实倍率依次取：请求时记下的、当时的倍率变动记录、现在的快照、直连渠道设置的倍率；
// 都没有时（上游分组已删除）用路由当时的倍率估算。
func (r *Sub2APICosts) KeyCosts(from, to time.Time) ([]KeyCost, error) {
	const sql = `
SELECT x.key_id, x.channel_id, x.model, COUNT(*) AS requests,
	SUM(x.list_cost) AS list_cost,
	SUM(x.list_cost * COALESCE(x.ratio, x.route_rate)) AS cost,
	SUM(CASE WHEN x.ratio IS NULL THEN x.list_cost * x.route_rate ELSE 0 END) AS guessed
FROM (
	SELECT l.gateway_key_id AS key_id, l.channel_id AS channel_id, l.requested_model AS model,
		l.total_cost AS list_cost, l.rate_multiplier AS route_rate,
		COALESCE(
			l.source_ratio,
			(SELECT c.new_ratio FROM rate_change_logs c
				WHERE c.channel_id = l.channel_id AND c.model_name = l.source_group_name AND c.changed_at <= l.created_at
				ORDER BY c.changed_at DESC LIMIT 1),
			(SELECT c.old_ratio FROM rate_change_logs c
				WHERE c.channel_id = l.channel_id AND c.model_name = l.source_group_name AND c.changed_at > l.created_at
				ORDER BY c.changed_at ASC LIMIT 1),
			s.ratio,
			CASE WHEN p.default_billing_rate > 0 THEN p.default_billing_rate END
		) AS ratio
	FROM gateway_usage_logs l
	LEFT JOIN rate_snapshots s ON l.gateway_provider_id = 0 AND s.channel_id = l.channel_id AND s.model_name = l.source_group_name
	LEFT JOIN gateway_providers p ON p.id = l.gateway_provider_id
	WHERE l.success = ? AND l.created_at >= ? AND l.created_at < ?
) x
GROUP BY x.key_id, x.channel_id, x.model`
	var list []KeyCost
	return list, r.db.Raw(sql, true, from, to).Scan(&list).Error
}

// KeyRoute 密钥所在网关组里启用中的一条路由。Ratio 为空表示不知道上游倍率。
type KeyRoute struct {
	KeyID     uint
	ChannelID uint
	Ratio     *float64
}

func (r *Sub2APICosts) KeyRoutes() ([]KeyRoute, error) {
	const sql = `
SELECT k.id AS key_id, t.source_channel_id AS channel_id,
	CASE WHEN t.gateway_provider_id > 0 THEN p.default_billing_rate ELSE s.ratio END AS ratio
FROM gateway_keys k
JOIN gateway_routes t ON t.gateway_group_id = k.group_id
LEFT JOIN rate_snapshots s ON t.gateway_provider_id = 0 AND s.channel_id = t.source_channel_id AND s.model_name = t.source_group_name
LEFT JOIN gateway_providers p ON p.id = t.gateway_provider_id
WHERE t.enabled = ?`
	var list []KeyRoute
	return list, r.db.Raw(sql, true).Scan(&list).Error
}

// GatewayKeyName 供选择的网关密钥，只有名称。
type GatewayKeyName struct {
	ID        uint   `json:"id"`
	Name      string `json:"name"`
	GroupName string `json:"group_name"`
}

func (r *Sub2APICosts) Keys() ([]GatewayKeyName, error) {
	var list []GatewayKeyName
	return list, r.db.Raw(`
SELECT k.id, k.name, COALESCE(g.name, '') AS group_name
FROM gateway_keys k LEFT JOIN gateway_groups g ON g.id = k.group_id
ORDER BY k.id`).Scan(&list).Error
}

// Channels 上游渠道，算充值倍率用。
func (r *Sub2APICosts) Channels() ([]Channel, error) {
	var list []Channel
	return list, r.db.Select("id", "name", "recharge_multiplier", "recharge_multiplier_mode").Order("sort_order ASC, id ASC").Find(&list).Error
}

// Ratios 所有渠道现在的分组倍率。
func (r *Sub2APICosts) Ratios() ([]RateSnapshot, error) {
	var list []RateSnapshot
	return list, r.db.Order("channel_id ASC, model_name ASC").Find(&list).Error
}
