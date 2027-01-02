package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/gin-gonic/gin"
)

// splitContextReferences returns bounded, namespaced hashes separated into:
//   - hardRefs: truly upstream-stateful references (previous_response_id / resp_*)
//     that must stay pinned to the original route and never fail over.
//   - softRefs: portable encrypted reasoning blocks (encrypted_content) that
//     prefer the original route for prompt-cache locality when healthy, but
//     safely unpin and fail over if the route is disabled, cooling down, or fails.
func splitContextReferences(body []byte, output bool) (hardRefs []string, softRefs []string) {
	var root any
	if json.Unmarshal(body, &root) != nil {
		return nil, nil
	}
	seenHard := map[string]bool{}
	seenSoft := map[string]bool{}
	total := 0
	addHard := func(kind, value string) {
		if value == "" || total >= 128 {
			return
		}
		h := sha256.Sum256([]byte(kind + ":" + value))
		key := hex.EncodeToString(h[:])
		if !seenHard[key] {
			seenHard[key] = true
			hardRefs = append(hardRefs, key)
			total++
		}
	}
	addSoft := func(kind, value string) {
		if value == "" || total >= 128 {
			return
		}
		h := sha256.Sum256([]byte(kind + ":" + value))
		key := hex.EncodeToString(h[:])
		if !seenSoft[key] {
			seenSoft[key] = true
			softRefs = append(softRefs, key)
			total++
		}
	}
	var walk func(any)
	walk = func(v any) {
		if total >= 128 {
			return
		}
		switch x := v.(type) {
		case map[string]any:
			for k, item := range x {
				if s, ok := item.(string); ok {
					switch {
					case k == "encrypted_content":
						addSoft("encrypted", s)
					case !output && k == "previous_response_id":
						addHard("response", s)
					case output && k == "id" && strings.HasPrefix(s, "resp_"):
						addHard("response", s)
					}
				}
				walk(item)
			}
		case []any:
			for _, item := range x {
				walk(item)
			}
		}
	}
	walk(root)
	return hardRefs, softRefs
}

// contextReferences returns all bounded, namespaced context hashes (hard + soft).
func contextReferences(body []byte, output bool) []string {
	hardRefs, softRefs := splitContextReferences(body, output)
	if len(hardRefs) == 0 {
		return softRefs
	}
	if len(softRefs) == 0 {
		return hardRefs
	}
	out := make([]string, 0, len(hardRefs)+len(softRefs))
	out = append(out, hardRefs...)
	out = append(out, softRefs...)
	return out
}

// preferSoftContextRoute moves the soft-preferred route to index 0 if it is
// currently present in candidates, preserving the exact failover order of all
// remaining backup routes.
func preferSoftContextRoute(candidates []ScoredRoute, preferredRouteID uint) []ScoredRoute {
	if preferredRouteID == 0 || len(candidates) <= 1 {
		return candidates
	}
	idx := -1
	for i := range candidates {
		if candidates[i].Route.ID == preferredRouteID {
			idx = i
			break
		}
	}
	if idx <= 0 {
		return candidates
	}
	out := make([]ScoredRoute, 0, len(candidates))
	out = append(out, candidates[idx])
	out = append(out, candidates[:idx]...)
	out = append(out, candidates[idx+1:]...)
	return out
}

// forgetSoftContextRoute 在路由失败后解除本对话对它的软亲和。
//
// 亲和只为省缓存。不解除的话，用户每次重试都会带着同样的 encrypted_content 回到刚失败的
// 路由，而组的冷却可能是 0，没有别的机制能把对话拉出来。
func (rt *Runtime) forgetSoftContextRoute(requestID string, keyID, groupID, routeID uint, softRefs []string) {
	removed, err := rt.Routes.ForgetContextRoute(keyID, groupID, routeID, softRefs)
	if rt.Log == nil {
		return
	}
	if err != nil {
		rt.Log.Warn("release soft context affinity failed", "request_id", requestID, "route_id", routeID, "err", err)
	} else if removed > 0 {
		rt.Log.Info("soft context affinity released after failure", "request_id", requestID, "group_id", groupID, "route_id", routeID, "refs", removed)
	}
}

func (rt *Runtime) captureContext(c *gin.Context, body []byte) {
	keyID := c.GetUint("context_key_id")
	groupID := c.GetUint("context_group_id")
	routeID := c.GetUint("context_route_id")
	if keyID == 0 || groupID == 0 || routeID == 0 || rt.Routes == nil {
		return
	}
	if err := rt.Routes.RememberContextRoute(keyID, groupID, routeID, contextReferences(body, true)); err != nil && rt.Log != nil {
		rt.Log.Warn("save upstream context affinity failed", "route_id", routeID, "err", err)
	}
}
