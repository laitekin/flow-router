package storage

import (
	"encoding/json"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// GatewayPluginTarget 插件绑定的上游：同步渠道（monitor）或直连渠道（provider）。
type GatewayPluginTarget struct {
	SourceKind string `json:"source_kind"`
	SourceID   uint   `json:"source_id"`
}

// GatewayPlugin 上游插件的开关与绑定。没有记录就是从未启用过。
type GatewayPlugin struct {
	ID          uint       `gorm:"primaryKey"`
	PluginKey   string     `gorm:"size:160;not null;uniqueIndex"`
	Enabled     bool       `gorm:"not null"`
	TargetsJSON string     `gorm:"type:text"` // []GatewayPluginTarget；停用后保留，方便再次启用
	EnabledAt   *time.Time // 最近一次启用
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (GatewayPlugin) TableName() string { return "gateway_plugins" }

func (p GatewayPlugin) Targets() ([]GatewayPluginTarget, error) {
	if p.TargetsJSON == "" {
		return nil, nil
	}
	var list []GatewayPluginTarget
	return list, json.Unmarshal([]byte(p.TargetsJSON), &list)
}

type GatewayPlugins struct{ db *gorm.DB }

func NewGatewayPlugins(db *gorm.DB) *GatewayPlugins { return &GatewayPlugins{db: db} }

func (r *GatewayPlugins) List() ([]GatewayPlugin, error) {
	var list []GatewayPlugin
	return list, r.db.Order("id").Find(&list).Error
}

// Save 写入开关与绑定；从停用变为启用时更新 EnabledAt。
func (r *GatewayPlugins) Save(key string, enabled bool, targets []GatewayPluginTarget) error {
	raw, err := json.Marshal(targets)
	if err != nil {
		return err
	}
	return r.db.Transaction(func(tx *gorm.DB) error {
		var old []GatewayPlugin
		if err := tx.Where("plugin_key = ?", key).Limit(1).Find(&old).Error; err != nil {
			return err
		}
		row := GatewayPlugin{PluginKey: key, Enabled: enabled, TargetsJSON: string(raw)}
		if len(old) > 0 {
			row.EnabledAt = old[0].EnabledAt
		}
		if enabled && (len(old) == 0 || !old[0].Enabled) {
			now := time.Now()
			row.EnabledAt = &now
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "plugin_key"}},
			DoUpdates: clause.AssignmentColumns([]string{"enabled", "targets_json", "enabled_at", "updated_at"}),
		}).Create(&row).Error
	})
}
