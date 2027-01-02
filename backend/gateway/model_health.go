package gateway

import (
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/storage"
)

// deferCoolingRoutes 把冷却中的路由排到最后，而不是禁用：健康路由全部保留，冷却中的只留
// 最快恢复的一条兜底，其 ID 由 resting 返回（没有则为 0）。
//
// 冷却只说明这条路由刚坏过。别的路由都不可用时，试它总好过直接 503；只留一条，
// 是为了整组都坏时每个请求只打一次上游。
func (rt *Runtime) deferCoolingRoutes(routes []storage.GatewayRoute, model string, pinned bool) (out []storage.GatewayRoute, resting uint, ok bool) {
	ids := make([]uint, 0, len(routes))
	for _, r := range routes {
		ids = append(ids, r.ID)
	}
	cooldowns, err := rt.Routes.ModelCooldowns(ids, model, time.Now())
	if err != nil {
		if rt.Log != nil {
			rt.Log.Error("read model cooldown failed", "err", err, "model", model)
		}
		return nil, 0, false
	}
	if len(cooldowns) == 0 {
		return routes, 0, true
	}
	out = make([]storage.GatewayRoute, 0, len(routes))
	var soonest *storage.GatewayRoute
	cooling := []uint{}
	for i := range routes {
		cd, isCooling := cooldowns[routes[i].ID]
		if !isCooling {
			out = append(out, routes[i])
			continue
		}
		cooling = append(cooling, routes[i].ID)
		if soonest == nil || cd.Until.Before(cooldowns[soonest.ID].Until) {
			soonest = &routes[i]
		}
	}
	if rt.Log != nil {
		rt.Log.Info("gateway model cooldown skip", "model", model, "route_ids", cooling, "pinned_context", pinned, "remaining_routes", len(out), "last_resort_route_id", soonest.ID)
	}
	return append(out, *soonest), soonest.ID, true
}

// restingLast 把冷却中的兜底路由移到候选末尾，其余顺序不变。
func restingLast(candidates []ScoredRoute, resting uint) []ScoredRoute {
	if resting == 0 {
		return candidates
	}
	out := make([]ScoredRoute, 0, len(candidates))
	var last []ScoredRoute
	for _, cand := range candidates {
		if cand.Route.ID == resting {
			last = append(last, cand)
		} else {
			out = append(out, cand)
		}
	}
	return append(out, last...)
}

// hasReadyRoute 是否还有不在冷却中的候选。首字超时只在这时启用：
// 为了换去一条刚坏过的路由而掐断一个只是慢的请求，得不偿失。
func hasReadyRoute(candidates []ScoredRoute, resting uint) bool {
	for _, cand := range candidates {
		if cand.Route.ID != resting {
			return true
		}
	}
	return false
}

const (
	// 连续几次首字超时才冷却。长上下文在哪条路由上都可能慢一次；连续慢才是路由的问题。
	slowStartsToCool = 2
	// 距上次首字超时多久后重新计数。
	slowStartForget = 30 * time.Minute
)

type slowStartKey struct {
	routeID uint
	model   string
}

type slowStartRun struct {
	count int
	at    time.Time
}

// slowStarts 按路由 + 模型记录连续首字超时次数；零值可用，只存内存。
type slowStarts struct {
	mu   sync.Mutex
	runs map[slowStartKey]slowStartRun
}

// note 记一次首字超时，返回是否已达到冷却次数。
func (s *slowStarts) note(routeID uint, model string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runs == nil {
		s.runs = map[slowStartKey]slowStartRun{}
	}
	for key, run := range s.runs {
		if now.Sub(run.at) > slowStartForget {
			delete(s.runs, key)
		}
	}
	key := slowStartKey{routeID, model}
	run := slowStartRun{count: s.runs[key].count + 1, at: now}
	s.runs[key] = run
	return run.count >= slowStartsToCool
}

func (s *slowStarts) clear(routeID uint, model string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.runs, slowStartKey{routeID, model})
}

// noteModelSuccess 路由答上来了：结束冷却，并清掉首字超时计数。
func (rt *Runtime) noteModelSuccess(routeID uint, model string, started time.Time) {
	rt.slow.clear(routeID, model)
	_ = rt.Routes.NoteModelSuccess(routeID, model, started)
}

func (rt *Runtime) coolModel(routeID uint, model, reason, requestID string, seconds int) *time.Time {
	if seconds <= 0 || model == "" {
		return nil
	}
	row, err := rt.Routes.NoteModelFailure(routeID, model, reason, requestID, time.Duration(seconds)*time.Second, time.Now())
	if err != nil {
		if rt.Log != nil {
			rt.Log.Error("write model cooldown failed", "route_id", routeID, "model", model, "err", err)
		}
		return nil
	}
	if row == nil {
		return nil
	}
	if rt.Log != nil {
		rt.Log.Warn("gateway model cooldown started", "request_id", requestID, "route_id", routeID, "model", model, "failures", row.Failures, "cooldown_until", row.Until, "reason", reason)
	}
	return &row.Until
}
