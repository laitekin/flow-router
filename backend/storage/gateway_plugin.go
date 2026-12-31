package storage

import (
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
)

// gatewayPluginKeepRevisions 每个上传插件保留的历史版本数，供回退。
const gatewayPluginKeepRevisions = 20

// GatewayPluginBinding 插件的生效范围，Kind 的取值见 gateway/plugin。
type GatewayPluginBinding struct {
	Kind string `json:"kind"`
	ID   uint   `json:"id,omitempty"`
}

// GatewayPlugin 插件的开关、范围和配置。内置插件没有记录就是从未启用过。
type GatewayPlugin struct {
	ID           uint       `gorm:"primaryKey"`
	PluginKey    string     `gorm:"size:160;not null;uniqueIndex"`
	Enabled      bool       `gorm:"not null"`
	BindingsJSON string     `gorm:"type:text"` // []GatewayPluginBinding；停用后保留，方便再次启用
	ConfigCipher string     `gorm:"type:text"` // 加密的 JSON 对象，可能含密钥
	RevisionID   uint       `gorm:"not null"`  // 正在使用的代码版本；内置插件为 0
	EnabledAt    *time.Time // 最近一次启用
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (GatewayPlugin) TableName() string { return "gateway_plugins" }

func (p *GatewayPlugin) Bindings() ([]GatewayPluginBinding, error) {
	if p.BindingsJSON == "" {
		return nil, nil
	}
	var list []GatewayPluginBinding
	return list, json.Unmarshal([]byte(p.BindingsJSON), &list)
}

func (p *GatewayPlugin) SetBindings(list []GatewayPluginBinding) error {
	raw, err := json.Marshal(list)
	p.BindingsJSON = string(raw)
	return err
}

// GatewayPluginRevision 上传插件的一个代码版本，写入后不再修改。
type GatewayPluginRevision struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	PluginKey string    `gorm:"size:160;not null;index" json:"-"`
	Version   string    `gorm:"size:64;not null" json:"version"`
	SHA256    string    `gorm:"size:64;not null" json:"sha256"`
	Source    string    `gorm:"size:1048576;not null" json:"source,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

func (GatewayPluginRevision) TableName() string { return "gateway_plugin_revisions" }

type GatewayPlugins struct{ db *gorm.DB }

func NewGatewayPlugins(db *gorm.DB) *GatewayPlugins { return &GatewayPlugins{db: db} }

func (r *GatewayPlugins) List() ([]GatewayPlugin, error) {
	var list []GatewayPlugin
	return list, r.db.Order("id").Find(&list).Error
}

// Update 读出（没有则新建）、修改并保存一个插件；从停用变为启用时更新 EnabledAt。
// rev 不为 nil 时同时写入新代码版本并切换过去。
func (r *GatewayPlugins) Update(key string, rev *GatewayPluginRevision, change func(*GatewayPlugin) error) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		var row GatewayPlugin
		err := tx.Where("plugin_key = ?", key).Take(&row).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		row.PluginKey = key
		wasEnabled := row.Enabled
		if err := change(&row); err != nil {
			return err
		}
		if row.Enabled && !wasEnabled {
			now := time.Now()
			row.EnabledAt = &now
		}
		if rev != nil {
			rev.PluginKey = key
			if err := tx.Create(rev).Error; err != nil {
				return err
			}
			row.RevisionID = rev.ID
		}
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		if rev == nil {
			return nil
		}
		var stale []uint
		if err := tx.Model(&GatewayPluginRevision{}).Where("plugin_key = ? AND id <> ?", key, row.RevisionID).
			Order("id DESC").Offset(gatewayPluginKeepRevisions-1).Limit(1000).Pluck("id", &stale).Error; err != nil || len(stale) == 0 {
			return err
		}
		return tx.Delete(&GatewayPluginRevision{}, stale).Error
	})
}

// Delete 删除插件及其全部版本。
func (r *GatewayPlugins) Delete(key string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("plugin_key = ?", key).Delete(&GatewayPluginRevision{}).Error; err != nil {
			return err
		}
		return tx.Where("plugin_key = ?", key).Delete(&GatewayPlugin{}).Error
	})
}

// Revisions 从新到旧列出版本，不含代码。
func (r *GatewayPlugins) Revisions(key string) ([]GatewayPluginRevision, error) {
	var list []GatewayPluginRevision
	return list, r.db.Omit("source").Where("plugin_key = ?", key).Order("id DESC").Find(&list).Error
}

// Revision 读取一个版本，含代码。
func (r *GatewayPlugins) Revision(key string, id uint) (*GatewayPluginRevision, error) {
	var rev GatewayPluginRevision
	if err := r.db.Where("plugin_key = ?", key).Take(&rev, id).Error; err != nil {
		return nil, err
	}
	return &rev, nil
}
