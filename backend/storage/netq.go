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

// NetqWindow 一个拨测目标几分钟里的结果。
type NetqWindow struct {
	Target   string  `gorm:"primaryKey;size:45"`
	AtMS     int64   `gorm:"primaryKey;autoIncrement:false;index"`
	Sent     int     `gorm:"not null"`
	Received int     `gorm:"not null"`
	RTT      float64 `gorm:"column:rtt;not null"` // 中位数；一个都没回时是 0
	MaxRTT   float64 `gorm:"column:max_rtt;not null"`
}

func (NetqWindow) TableName() string { return "netq_windows" }

// NetqTrace 一次路由追踪。
type NetqTrace struct {
	Target   string `gorm:"primaryKey;size:45"`
	AtMS     int64  `gorm:"primaryKey;autoIncrement:false;index"`
	Reason   string `gorm:"size:16;not null"`
	HopsJSON string `gorm:"type:text;not null"`
}

func (NetqTrace) TableName() string { return "netq_traces" }

// NetqIncident 一次线路劣化，从变差到恢复。一直保留。
type NetqIncident struct {
	ID        uint    `gorm:"primaryKey" json:"id"`
	Kind      string  `gorm:"size:16;not null;index" json:"kind"` // probe 拨测发现的，users 真实用户变慢
	Scope     string  `gorm:"size:64;not null" json:"scope"`      // 哪些运营商，逗号隔开
	StartedMS int64   `gorm:"not null;index" json:"started_at"`
	EndedMS   *int64  `gorm:"index" json:"ended_at"` // 空表示还没恢复
	Severity  int     `gorm:"not null" json:"severity"`
	RTT       float64 `gorm:"column:rtt;not null" json:"rtt"` // 最差的时候
	BaseRTT   float64 `gorm:"column:base_rtt;not null" json:"base_rtt"`
	LossPct   float64 `gorm:"not null" json:"loss_pct"`
	BaseLoss  float64 `gorm:"not null" json:"base_loss"`
	Users     int     `gorm:"not null" json:"users"`
	Title     string  `gorm:"size:255;not null" json:"title"`
	Cause     string  `gorm:"type:text;not null" json:"cause"`
	Advice    string  `gorm:"type:text;not null" json:"advice"`
	Target    string  `gorm:"size:45;not null;default:''" json:"target"` // 看哪个目标的路由
	// 最近一次提醒：什么时候、当时多严重。0 表示没提醒过
	NotifiedMS       int64 `gorm:"not null;default:0" json:"-"`
	NotifiedSeverity int   `gorm:"not null;default:0" json:"-"`
	Announced        bool  `gorm:"not null;default:false" json:"-"` // 恢复也说过了
}

func (NetqIncident) TableName() string { return "netq_incidents" }

// NetqCheck 从用户那边测的一次：两个入口各要多久。网页自动测的，或用户跑诊断命令测的。
type NetqCheck struct {
	ID         uint    `gorm:"primaryKey"`
	AtMS       int64   `gorm:"not null;index"`
	Source     string  `gorm:"size:8;not null"` // web / cmd
	Code       string  `gorm:"size:16;not null;default:'';index"`
	UserID     int64   `gorm:"not null;index"`
	UserEmail  string  `gorm:"size:255;not null;default:''"`
	IP         string  `gorm:"size:45;not null;default:''"` // 几天后截到网段
	Province   string  `gorm:"size:32;not null;default:''"`
	ISP        string  `gorm:"column:isp;size:16;not null;default:''"`
	Colo       string  `gorm:"size:8;not null;default:''"`
	Main       float64 // 连上以后一个来回的中位数，毫秒；0 表示一次都没通
	Direct     float64
	MainCold   float64 // 从零开始连上要多久
	DirectCold float64
	DetailJSON string `gorm:"type:text;not null;default:''"`
}

func (NetqCheck) TableName() string { return "netq_checks" }

// NetqCheckCode 一条诊断命令的编号，认得出是给谁的，过一天作废。
type NetqCheckCode struct {
	Code      string `gorm:"primaryKey;size:16"`
	UserID    int64  `gorm:"not null;index"`
	UserEmail string `gorm:"size:255;not null;default:''"`
	CreatedMS int64  `gorm:"not null;index"`
	Runs      int    `gorm:"not null;default:0"`
}

func (NetqCheckCode) TableName() string { return "netq_check_codes" }

// NetqCheckSettings 测速要用的几个地址，只有一行。直连地址等于服务器的真实地址，只给登录了的人。
type NetqCheckSettings struct {
	ID        uint   `gorm:"primaryKey" json:"-"`
	MainURL   string `gorm:"size:255;not null;default:''" json:"main_url"`
	DirectURL string `gorm:"size:255;not null;default:''" json:"direct_url"`
	PortalURL string `gorm:"size:255;not null;default:''" json:"portal_url"`
	Enabled   bool   `gorm:"not null;default:false" json:"enabled"`
}

func (NetqCheckSettings) TableName() string { return "netq_check_settings" }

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

// AddProbes 存下拨测结果和路由追踪；重发的不会重复。
func (r *Netq) AddProbes(windows []NetqWindow, traces []NetqTrace) error {
	once := r.db.Clauses(clause.OnConflict{DoNothing: true})
	if len(windows) > 0 {
		if err := once.CreateInBatches(&windows, 200).Error; err != nil {
			return err
		}
	}
	if len(traces) > 0 {
		return once.CreateInBatches(&traces, 50).Error
	}
	return nil
}

// Windows [from, to) 之间的拨测结果，从早到晚。
func (r *Netq) Windows(from, to time.Time) ([]NetqWindow, error) {
	var list []NetqWindow
	return list, r.db.Where("at_ms >= ? AND at_ms < ?", from.UnixMilli(), to.UnixMilli()).Order("at_ms ASC").Find(&list).Error
}

// Traces 一个目标在 before 之前的路由追踪，新的在前。
func (r *Netq) Traces(target, reason string, before time.Time, limit int) ([]NetqTrace, error) {
	var list []NetqTrace
	return list, r.db.Where("target = ? AND reason = ? AND at_ms < ?", target, reason, before.UnixMilli()).Order("at_ms DESC").Limit(limit).Find(&list).Error
}

func (r *Netq) DeleteProbesBefore(windows, traces time.Time) error {
	if err := r.db.Where("at_ms < ?", windows.UnixMilli()).Delete(&NetqWindow{}).Error; err != nil {
		return err
	}
	return r.db.Where("at_ms < ?", traces.UnixMilli()).Delete(&NetqTrace{}).Error
}

func (r *Netq) SaveIncident(i *NetqIncident) error { return r.db.Save(i).Error }

// OpenIncidents 还没恢复的。
func (r *Netq) OpenIncidents() ([]NetqIncident, error) {
	list := []NetqIncident{}
	return list, r.db.Where("ended_ms IS NULL").Order("started_ms ASC, id ASC").Find(&list).Error
}

// Incidents 新的在前。
func (r *Netq) Incidents(limit int) ([]NetqIncident, error) {
	list := []NetqIncident{}
	return list, r.db.Order("started_ms DESC, id DESC").Limit(limit).Find(&list).Error
}

func (r *Netq) Incident(id uint) (*NetqIncident, error) {
	var i NetqIncident
	if err := r.db.First(&i, id).Error; err != nil {
		return nil, err
	}
	return &i, nil
}

func (r *Netq) AddCheck(c *NetqCheck) error { return r.db.Create(c).Error }

// ChecksSince 新的在前。
func (r *Netq) ChecksSince(from time.Time, limit int) ([]NetqCheck, error) {
	var list []NetqCheck
	return list, r.db.Where("at_ms >= ?", from.UnixMilli()).Order("at_ms DESC, id DESC").Limit(limit).Find(&list).Error
}

// CountChecks 一个人某段时间以来测了几次。
func (r *Netq) CountChecks(userID int64, source string, from time.Time) (int64, error) {
	var n int64
	return n, r.db.Model(&NetqCheck{}).Where("user_id = ? AND source = ? AND at_ms >= ?", userID, source, from.UnixMilli()).Count(&n).Error
}

func (r *Netq) AddCheckCode(c *NetqCheckCode) error { return r.db.Create(c).Error }

func (r *Netq) CountCheckCodes(userID int64, from time.Time) (int64, error) {
	var n int64
	return n, r.db.Model(&NetqCheckCode{}).Where("user_id = ? AND created_ms >= ?", userID, from.UnixMilli()).Count(&n).Error
}

func (r *Netq) CheckCode(code string, from time.Time) (*NetqCheckCode, error) {
	var c NetqCheckCode
	if err := r.db.Where("code = ? AND created_ms >= ?", code, from.UnixMilli()).First(&c).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

// UseCheckCode 记一次使用；已经用满 most 次的返回 false。
func (r *Netq) UseCheckCode(code string, most int) (bool, error) {
	res := r.db.Model(&NetqCheckCode{}).Where("code = ? AND runs < ?", code, most).Update("runs", gorm.Expr("runs + 1"))
	return res.RowsAffected == 1, res.Error
}

func (r *Netq) CheckSettings() (*NetqCheckSettings, error) {
	s := NetqCheckSettings{ID: 1}
	return &s, r.db.Where("id = ?", 1).Limit(1).Find(&s).Error
}

func (r *Netq) SaveCheckSettings(s *NetqCheckSettings) error {
	s.ID = 1
	return r.db.Save(s).Error
}

// TrimChecks 删掉过期的，把旧的完整 IP 截到网段。
func (r *Netq) TrimChecks(drop, shorten time.Time, network func(string) string) error {
	if err := r.db.Where("at_ms < ?", drop.UnixMilli()).Delete(&NetqCheck{}).Error; err != nil {
		return err
	}
	if err := r.db.Where("created_ms < ?", drop.UnixMilli()).Delete(&NetqCheckCode{}).Error; err != nil {
		return err
	}
	var list []NetqCheck
	if err := r.db.Select("id", "ip").Where("at_ms < ? AND ip NOT LIKE '%/%' AND ip <> ''", shorten.UnixMilli()).Limit(1000).Find(&list).Error; err != nil {
		return err
	}
	for _, c := range list {
		if err := r.db.Model(&NetqCheck{}).Where("id = ?", c.ID).Update("ip", network(c.IP)).Error; err != nil {
			return err
		}
	}
	return nil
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
