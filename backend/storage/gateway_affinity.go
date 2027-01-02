package storage

import (
	"fmt"
	"time"

	"gorm.io/gorm/clause"
)

// GatewayContextAffinity stores hashes only, never response content or tokens.
type GatewayContextAffinity struct {
	KeyID       uint   `gorm:"primaryKey"`
	GroupID     uint   `gorm:"primaryKey"`
	Fingerprint string `gorm:"primaryKey;size:64"`
	RouteID     uint
	ExpiresAt   time.Time `gorm:"index"`
}

const (
	contextAffinityTTL = 7 * 24 * time.Hour
	// A ChatGPT conversation's prompt cache lasts about an hour unread. After
	// that, staying on a route saves nothing, so the conversation is routed
	// normally again instead of remaining on a backup for days.
	softContextAffinityIdle = time.Hour
)

func (r *GatewayRoutes) ResolveContextRoute(keyID, groupID uint, refs []string) (uint, error) {
	if len(refs) == 0 {
		return 0, nil
	}
	var rows []GatewayContextAffinity
	err := r.db.Where("key_id = ? AND group_id = ? AND fingerprint IN ? AND expires_at > ?", keyID, groupID, refs, time.Now()).Find(&rows).Error
	if err != nil {
		return 0, err
	}
	var route uint
	for _, row := range rows {
		if route != 0 && route != row.RouteID {
			return 0, fmt.Errorf("context contains references from different upstream routes; start a new conversation")
		}
		route = row.RouteID
	}
	return route, nil
}

// ResolveSoftContextRoute returns the most recently recorded route for soft
// reasoning/cache references (such as encrypted_content). Unlike hard stateful
// references (previous_response_id), mixed routes after a failover are valid
// and prefer the newest route so ongoing conversations stay cache-sticky on the
// failover target without triggering 409 conflicts. References last recorded
// more than softContextAffinityIdle ago no longer count.
func (r *GatewayRoutes) ResolveSoftContextRoute(keyID, groupID uint, refs []string) (uint, error) {
	if len(refs) == 0 {
		return 0, nil
	}
	var row GatewayContextAffinity
	freshUntil := time.Now().Add(contextAffinityTTL - softContextAffinityIdle)
	err := r.db.
		Where("key_id = ? AND group_id = ? AND fingerprint IN ? AND expires_at > ?", keyID, groupID, refs, freshUntil).
		Order("expires_at DESC").
		Limit(1).
		Find(&row).Error
	if err != nil {
		return 0, err
	}
	return row.RouteID, nil
}

func (r *GatewayRoutes) RememberContextRoute(keyID, groupID, routeID uint, refs []string) error {
	if len(refs) == 0 {
		return nil
	}
	now := time.Now()
	if err := r.db.Where("expires_at < ?", now).Delete(&GatewayContextAffinity{}).Error; err != nil {
		return err
	}
	rows := make([]GatewayContextAffinity, 0, len(refs))
	for _, ref := range refs {
		rows = append(rows, GatewayContextAffinity{KeyID: keyID, GroupID: groupID, RouteID: routeID, Fingerprint: ref, ExpiresAt: now.Add(contextAffinityTTL)})
	}
	return r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error
}

// ForgetContextRoute drops the bindings that tie refs to routeID and reports how
// many were removed. Bindings of the same conversation to other routes stay.
func (r *GatewayRoutes) ForgetContextRoute(keyID, groupID, routeID uint, refs []string) (int64, error) {
	if len(refs) == 0 || routeID == 0 {
		return 0, nil
	}
	res := r.db.
		Where("key_id = ? AND group_id = ? AND route_id = ? AND fingerprint IN ?", keyID, groupID, routeID, refs).
		Delete(&GatewayContextAffinity{})
	return res.RowsAffected, res.Error
}

// ResolveSessionRoute returns the route a conversation last ran on and when that
// binding expires. A zero route means there is no live binding.
func (r *GatewayRoutes) ResolveSessionRoute(keyID, groupID uint, ref string) (uint, time.Time, error) {
	if ref == "" {
		return 0, time.Time{}, nil
	}
	var row GatewayContextAffinity
	err := r.db.
		Where("key_id = ? AND group_id = ? AND fingerprint = ? AND expires_at > ?", keyID, groupID, ref, time.Now()).
		Limit(1).
		Find(&row).Error
	if err != nil {
		return 0, time.Time{}, err
	}
	return row.RouteID, row.ExpiresAt, nil
}

// BindSessionRoute points a conversation at routeID for ttl. Unlike
// RememberContextRoute, whose references are unique per response, the same ref
// is written on every turn, so an existing binding must be replaced: after a
// failover the conversation has to follow its cache to the new route.
func (r *GatewayRoutes) BindSessionRoute(keyID, groupID, routeID uint, ref string, ttl time.Duration) error {
	if ref == "" || routeID == 0 {
		return nil
	}
	now := time.Now()
	if err := r.db.Where("expires_at < ?", now).Delete(&GatewayContextAffinity{}).Error; err != nil {
		return err
	}
	row := GatewayContextAffinity{KeyID: keyID, GroupID: groupID, RouteID: routeID, Fingerprint: ref, ExpiresAt: now.Add(ttl)}
	return r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key_id"}, {Name: "group_id"}, {Name: "fingerprint"}},
		DoUpdates: clause.AssignmentColumns([]string{"route_id", "expires_at"}),
	}).Create(&row).Error
}
