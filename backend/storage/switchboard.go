package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrSwitchConflict 应用前这个组被别处改过，草稿已经过期。
var ErrSwitchConflict = errors.New("switchboard: group changed since it was loaded")

// GatewayLineFact 真实请求测出来的结论：一条上游线路用某种协议时，会不会保留历史思考。
type GatewayLineFact struct {
	ID            uint      `gorm:"primaryKey" json:"-"`
	Line          string    `gorm:"size:300;not null;uniqueIndex:idx_gateway_line_fact" json:"line"`
	Protocol      string    `gorm:"size:16;not null;uniqueIndex:idx_gateway_line_fact" json:"protocol"`
	ReasoningKept bool      `gorm:"not null" json:"reasoning_kept"`
	Model         string    `gorm:"size:256;not null;default:''" json:"model"`
	TestedAt      time.Time `gorm:"not null" json:"tested_at"`
}

func (GatewayLineFact) TableName() string { return "gateway_line_facts" }

// GatewaySwitchRecord 接线台的一次应用，GroupsJSON 里有每个组改动前后的样子。
type GatewaySwitchRecord struct {
	ID         uint      `gorm:"primaryKey"`
	GroupsJSON string    `gorm:"type:text;not null"`
	CreatedAt  time.Time `gorm:"index"`
}

func (GatewaySwitchRecord) TableName() string { return "gateway_switch_records" }

// GatewayLineKey 标识一条上游线路：同一渠道的同一个源分组，不管接在哪个组里都是同一条。
func GatewayLineKey(r *GatewayRoute) string {
	if r.NormalizeSourceKind() == GatewayRouteSourceProvider {
		return fmt.Sprintf("p%d", r.GatewayProviderID)
	}
	if r.SourceGroupID != nil && *r.SourceGroupID > 0 {
		return fmt.Sprintf("c%d:g%d", r.SourceChannelID, *r.SourceGroupID)
	}
	return fmt.Sprintf("c%d:n%s", r.SourceChannelID, strings.TrimSpace(r.SourceGroupName))
}

// GatewaySwitchVersion 一个组当前接线的指纹，只含接线台能改的内容。
// 冷却、统计等运行时状态变化不影响它。
func GatewaySwitchVersion(group *GatewayGroup, routes []GatewayRoute) string {
	list := append([]GatewayRoute(nil), routes...)
	sort.SliceStable(list, func(i, j int) bool { return list[i].Position < list[j].Position })
	h := sha256.New()
	fmt.Fprintln(h, group.RateSortDirection, group.RetryEnabled, group.RetryCount, group.FailoverEnabled, group.FailoverMax, group.FailoverOn4xx, group.BalanceFailoverEnabled)
	for i := range list {
		r := &list[i]
		fmt.Fprintln(h, r.ID, r.Enabled, r.UpstreamProtocol, r.RateConvertMode, r.RateConvertValue, GatewayLineKey(r))
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// GatewaySwitchChange 一个组要写成的样子。
type GatewaySwitchChange struct {
	Version string
	Group   *GatewayGroup
	Routes  []GatewayRoute // 全部路由，含停用的；顺序即先后
	// Keys 新路由的上游密钥，按 Routes 的下标；SaveForGroup 不接受调用方带来的密钥，要另外写。
	Keys map[int]GatewaySourceKey
}

type GatewaySourceKey struct {
	ID           int64
	Name, Cipher string
}

// ApplySwitch 把几个组的改动和历史一起写入：要么全部生效，要么都不生效。
func (r *GatewayRoutes) ApplySwitch(changes []GatewaySwitchChange, record *GatewaySwitchRecord) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		groups, routes := NewGatewayGroups(tx), NewGatewayRoutes(tx)
		for i := range changes {
			change := &changes[i]
			current, err := groups.FindByID(change.Group.ID)
			if err != nil {
				return err
			}
			existing, err := routes.ListByGroupID(change.Group.ID)
			if err != nil {
				return err
			}
			if GatewaySwitchVersion(current, existing) != change.Version {
				return fmt.Errorf("%w: %s", ErrSwitchConflict, current.Name)
			}
			if err := routes.SaveForGroup(change.Group.ID, change.Routes); err != nil {
				return err
			}
			for at, key := range change.Keys {
				if err := routes.UpdateSourceKey(change.Routes[at].ID, key.ID, key.Name, key.Cipher); err != nil {
					return err
				}
			}
			// 只写接线台管的列，不覆盖别处刚改的模型、提示词等设置
			g := change.Group
			if err := tx.Model(&GatewayGroup{}).Where("id = ?", g.ID).Updates(map[string]any{
				"rate_sort_direction": g.RateSortDirection, "retry_enabled": g.RetryEnabled, "retry_count": g.RetryCount,
				"failover_enabled": g.FailoverEnabled, "failover_max": g.FailoverMax, "failover_on4xx": g.FailoverOn4xx,
				"balance_failover_enabled": g.BalanceFailoverEnabled,
			}).Error; err != nil {
				return err
			}
		}
		return tx.Create(record).Error
	})
}

func (r *GatewayRoutes) ListAll() ([]GatewayRoute, error) {
	var list []GatewayRoute
	return list, r.db.Order("gateway_group_id ASC, position ASC, id ASC").Find(&list).Error
}

func (r *GatewayRoutes) SwitchRecords(limit int) ([]GatewaySwitchRecord, error) {
	var list []GatewaySwitchRecord
	return list, r.db.Order("id DESC").Limit(limit).Find(&list).Error
}

func (r *GatewayRoutes) LineFacts() ([]GatewayLineFact, error) {
	var list []GatewayLineFact
	return list, r.db.Order("id ASC").Find(&list).Error
}

func (r *GatewayRoutes) SaveLineFact(fact *GatewayLineFact) error {
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "line"}, {Name: "protocol"}},
		DoUpdates: clause.AssignmentColumns([]string{"reasoning_kept", "model", "tested_at"}),
	}).Create(fact).Error
}

// SourceRates 各渠道所有源分组的最新倍率快照。
func (r *GatewayRoutes) SourceRates() ([]RateSnapshot, error) {
	var list []RateSnapshot
	return list, r.db.Order("channel_id ASC, model_name ASC").Find(&list).Error
}

// GatewayRouteModelStat 一条路由上一个模型的请求结果。
type GatewayRouteModelStat struct {
	RouteID        uint
	RequestedModel string
	Total          int64
	OK             int64
	Missing        int64 // 上游说没有这个模型
	WebPage        int64 // 上游回的是网页，不是接口数据
	FirstTokenSum  float64
	FirstTokenN    int64
}

func (r *GatewayUsageLogs) RouteModelStats(since time.Time) ([]GatewayRouteModelStat, error) {
	cond, args := usageTimeCond(r.db, &since, nil)
	var rows []GatewayRouteModelStat
	err := r.db.Raw(`SELECT route_id, requested_model, COUNT(*) AS total,
		SUM(CASE WHEN success THEN 1 ELSE 0 END) AS ok,
		SUM(CASE WHEN NOT success AND status_code = 404 AND LOWER(upstream_error_body) LIKE '%model%' AND TRIM(upstream_error_body) NOT LIKE '<%' THEN 1 ELSE 0 END) AS missing,
		SUM(CASE WHEN NOT success AND TRIM(upstream_error_body) LIKE '<%' THEN 1 ELSE 0 END) AS web_page,
		COALESCE(SUM(CASE WHEN success THEN first_token_ms ELSE 0 END), 0) AS first_token_sum,
		SUM(CASE WHEN success AND first_token_ms IS NOT NULL THEN 1 ELSE 0 END) AS first_token_n
		FROM gateway_usage_logs WHERE route_id > 0`+cond+` GROUP BY route_id, requested_model`, args...).Scan(&rows).Error
	return rows, err
}

// GatewayDemand 用户用某种协议请求一个组的某个模型的次数，只算第一次尝试。
type GatewayDemand struct {
	GatewayGroupID  uint
	InboundProtocol string
	RequestedModel  string
	Total           int64
	OK              int64
}

func (r *GatewayUsageLogs) Demand(since time.Time) ([]GatewayDemand, error) {
	cond, args := usageTimeCond(r.db, &since, nil)
	var rows []GatewayDemand
	err := r.db.Raw(`SELECT gateway_group_id, inbound_protocol, requested_model, COUNT(*) AS total,
		SUM(CASE WHEN success THEN 1 ELSE 0 END) AS ok
		FROM gateway_usage_logs WHERE attempt = 1 AND inbound_protocol <> ''`+cond+`
		GROUP BY gateway_group_id, inbound_protocol, requested_model`, args...).Scan(&rows).Error
	return rows, err
}

// DecodeSwitchGroups 读出历史里的组快照。
func (rec *GatewaySwitchRecord) DecodeSwitchGroups(out any) error {
	return json.Unmarshal([]byte(rec.GroupsJSON), out)
}
