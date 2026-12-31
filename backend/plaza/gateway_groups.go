package plaza

import (
	"context"

	"github.com/bejix/upstream-ops/backend/storage"
)

// GatewayUse 一个 sub2api 分组通过某个网关密钥取货。
type GatewayUse struct {
	KeyID          uint    `json:"-"`
	GroupID        int64   `json:"group_id"`
	Name           string  `json:"name"`
	RateMultiplier float64 `json:"rate_multiplier"`
	Active         bool    `json:"active"`
}

// GatewayUses 哪些 sub2api 分组在用哪个网关密钥，按成本设置里的账号对应关系得出。
func (s *Service) GatewayUses(ctx context.Context) ([]GatewayUse, error) {
	site, err := s.requireSite()
	if err != nil {
		return nil, err
	}
	sources, err := s.costs.Sources(site.BaseURL)
	if err != nil {
		return nil, err
	}
	keyOf := map[int64]uint{}
	for _, src := range sources {
		if src.Kind == storage.CostFromGateway && src.GatewayKeyID > 0 {
			keyOf[src.AccountID] = src.GatewayKeyID
		}
	}
	cat, err := s.load(ctx, false)
	if err != nil {
		return nil, err
	}
	out := []GatewayUse{}
	for i := range cat.groups {
		g := &cat.groups[i]
		seen := map[uint]bool{}
		for _, account := range g.accountIDs {
			key := keyOf[account]
			if key == 0 || seen[key] {
				continue
			}
			seen[key] = true
			use := GatewayUse{KeyID: key, GroupID: g.ID, Name: g.Name, RateMultiplier: 1, Active: g.Status == "active"}
			if g.RateMultiplier != nil {
				use.RateMultiplier = *g.RateMultiplier
			}
			out = append(out, use)
		}
	}
	return out, nil
}
