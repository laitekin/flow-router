package api

import (
	"net/http"
	"strconv"

	"github.com/bejix/upstream-ops/backend/plaza"
	"github.com/gin-gonic/gin"
)

// registerSub2APIUsers 管理 sub2api 的用户（登录后可用）。每个操作单独列出，不做通用转发。
func registerSub2APIUsers(g *gin.RouterGroup, d *Deps) {
	if d.Plaza == nil {
		return
	}
	p := d.Plaza
	gp := g.Group("/sub2api")

	reply := func(c *gin.Context, data any, err error) {
		if err != nil {
			failPlaza(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	}
	// withUser 取出路径里的用户编号
	withUser := func(fn func(c *gin.Context, id int64) (any, error)) gin.HandlerFunc {
		return func(c *gin.Context) {
			id, ok := pathID(c, "id")
			if !ok {
				return
			}
			data, err := fn(c, id)
			reply(c, data, err)
		}
	}

	gp.GET("/users", func(c *gin.Context) {
		data, err := p.Users(c.Request.Context(), c.Request.URL.Query())
		reply(c, data, err)
	})
	gp.POST("/users", func(c *gin.Context) {
		var in plaza.UserEdit
		if !bind(c, &in) {
			return
		}
		data, err := p.CreateUser(c.Request.Context(), in)
		reply(c, data, err)
	})
	gp.GET("/users/:id", withUser(func(c *gin.Context, id int64) (any, error) { return p.User(c.Request.Context(), id) }))
	gp.PUT("/users/:id", func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in plaza.UserEdit
		if !ok || !bind(c, &in) {
			return
		}
		data, err := p.UpdateUser(c.Request.Context(), id, in)
		reply(c, data, err)
	})
	gp.DELETE("/users/:id", withUser(func(c *gin.Context, id int64) (any, error) { return true, p.DeleteUser(c.Request.Context(), id) }))
	gp.POST("/users/:id/balance", func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in plaza.BalanceEdit
		if !ok || !bind(c, &in) {
			return
		}
		data, err := p.AdjustBalance(c.Request.Context(), id, in, c.GetHeader("Idempotency-Key"))
		reply(c, data, err)
	})
	gp.GET("/users/:id/balance-history", withUser(func(c *gin.Context, id int64) (any, error) {
		return p.UserBalanceHistory(c.Request.Context(), id, c.Request.URL.Query())
	}))
	gp.GET("/users/:id/usage", withUser(func(c *gin.Context, id int64) (any, error) {
		return p.UserUsage(c.Request.Context(), id, c.DefaultQuery("period", "month"))
	}))
	gp.GET("/users/:id/rpm-status", withUser(func(c *gin.Context, id int64) (any, error) { return p.UserRPMStatus(c.Request.Context(), id) }))
	gp.GET("/users/:id/subscriptions", withUser(func(c *gin.Context, id int64) (any, error) { return p.UserSubscriptions(c.Request.Context(), id) }))
	gp.GET("/users/:id/api-keys", withUser(func(c *gin.Context, id int64) (any, error) {
		return p.UserKeys(c.Request.Context(), id, c.Request.URL.Query())
	}))
	gp.PUT("/users/:id/api-keys/:key", func(c *gin.Context) {
		id, ok := pathID(c, "id")
		if !ok {
			return
		}
		key, ok := pathID(c, "key")
		var in plaza.KeyEdit
		if !ok || !bind(c, &in) {
			return
		}
		data, err := p.UpdateUserKey(c.Request.Context(), id, key, in)
		reply(c, data, err)
	})
	gp.POST("/users/:id/replace-group", func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in struct {
			From int64 `json:"from"`
			To   int64 `json:"to"`
		}
		if !ok || !bind(c, &in) {
			return
		}
		data, err := p.ReplaceUserGroup(c.Request.Context(), id, in.From, in.To)
		reply(c, data, err)
	})
	gp.GET("/users/:id/quotas", withUser(func(c *gin.Context, id int64) (any, error) { return p.UserQuotas(c.Request.Context(), id) }))
	gp.PUT("/users/:id/quotas", func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in struct {
			Quotas []plaza.QuotaEdit `json:"quotas"`
		}
		if !ok || !bind(c, &in) {
			return
		}
		data, err := p.UpdateUserQuotas(c.Request.Context(), id, in.Quotas)
		reply(c, data, err)
	})
	gp.POST("/users/:id/quotas/reset", func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in struct {
			Platform string `json:"platform" binding:"required"`
			Window   string `json:"window" binding:"required"`
		}
		if !ok || !bind(c, &in) {
			return
		}
		data, err := p.ResetUserQuota(c.Request.Context(), id, in.Platform, in.Window)
		reply(c, data, err)
	})
	gp.GET("/users/:id/attributes", withUser(func(c *gin.Context, id int64) (any, error) { return p.UserAttributes(c.Request.Context(), id) }))
	gp.PUT("/users/:id/attributes", func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in struct {
			Values map[string]string `json:"values"`
		}
		if !ok || !bind(c, &in) {
			return
		}
		reply(c, true, p.SetUserAttributes(c.Request.Context(), id, in.Values))
	})

	// 批量
	type userIDs struct {
		UserIDs []int64 `json:"user_ids"`
	}
	gp.POST("/users-extra", func(c *gin.Context) {
		var in struct {
			UserIDs    []int64 `json:"user_ids"`
			Usage      bool    `json:"usage"`
			Attributes bool    `json:"attributes"`
		}
		if !bind(c, &in) {
			return
		}
		data, err := p.UsersExtra(c.Request.Context(), in.UserIDs, in.Usage, in.Attributes)
		reply(c, data, err)
	})
	gp.POST("/users-limits", func(c *gin.Context) {
		var in plaza.LimitsEdit
		if !bind(c, &in) {
			return
		}
		data, err := p.SetUsersLimits(c.Request.Context(), in)
		reply(c, data, err)
	})
	gp.POST("/users-disable", func(c *gin.Context) {
		var in userIDs
		if !bind(c, &in) {
			return
		}
		data, err := p.DisableUsers(c.Request.Context(), in.UserIDs)
		reply(c, data, err)
	})
	gp.POST("/users-delete", func(c *gin.Context) {
		var in userIDs
		if !bind(c, &in) {
			return
		}
		data, err := p.DeleteUsers(c.Request.Context(), in.UserIDs)
		reply(c, data, err)
	})
	gp.POST("/users-blacklist", func(c *gin.Context) {
		var in struct {
			Emails []string `json:"emails"`
		}
		if !bind(c, &in) {
			return
		}
		data, err := p.BlacklistedUsers(c.Request.Context(), in.Emails)
		reply(c, data, err)
	})
	gp.GET("/users-groups", func(c *gin.Context) {
		data, err := p.UserGroups(c.Request.Context())
		reply(c, data, err)
	})
	gp.GET("/users-changes", func(c *gin.Context) {
		user, _ := strconv.ParseInt(c.Query("user_id"), 10, 64)
		before, _ := strconv.ParseUint(c.Query("before"), 10, 32)
		data, err := p.UserChanges(user, uint(before))
		reply(c, data, err)
	})

	// 自定义字段
	gp.GET("/user-attributes", func(c *gin.Context) {
		data, err := p.AttributeDefinitions(c.Request.Context())
		reply(c, data, err)
	})
	gp.POST("/user-attributes", func(c *gin.Context) {
		var in plaza.AttributeEdit
		if !bind(c, &in) {
			return
		}
		data, err := p.SaveAttribute(c.Request.Context(), 0, in)
		reply(c, data, err)
	})
	gp.PUT("/user-attributes/:id", func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in plaza.AttributeEdit
		if !ok || !bind(c, &in) {
			return
		}
		data, err := p.SaveAttribute(c.Request.Context(), id, in)
		reply(c, data, err)
	})
	gp.DELETE("/user-attributes/:id", withUser(func(c *gin.Context, id int64) (any, error) {
		return true, p.DeleteAttribute(c.Request.Context(), id, c.Query("name"))
	}))
	gp.PUT("/user-attributes-order", func(c *gin.Context) {
		var in struct {
			IDs []int64 `json:"ids"`
		}
		if !bind(c, &in) {
			return
		}
		reply(c, true, p.ReorderAttributes(c.Request.Context(), in.IDs))
	})

	// 大缓存写：换号池时用户被多扣的钱
	gp.GET("/cache-writes", func(c *gin.Context) {
		data, err := p.CacheWrites(c.DefaultQuery("view", "pending"))
		reply(c, data, err)
	})
	gp.GET("/cache-writes/summary", func(c *gin.Context) {
		data, err := p.CacheWriteSummary()
		reply(c, data, err)
	})
	gp.PUT("/cache-writes/settings", func(c *gin.Context) {
		var in struct {
			Groups    []int64 `json:"groups"`
			MinTokens int     `json:"min_tokens"`
		}
		if !bind(c, &in) {
			return
		}
		if err := p.SaveCacheWriteSettings(c.Request.Context(), in.Groups, in.MinTokens); err != nil {
			reply(c, nil, err)
			return
		}
		p.ScanCacheWrites(c.Request.Context())
		reply(c, true, nil)
	})
	gp.POST("/cache-writes/:id/credit", func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in struct {
			Amount float64 `json:"amount"`
		}
		if !ok || !bind(c, &in) {
			return
		}
		data, err := p.CreditCacheWrite(c.Request.Context(), uint(id), in.Amount)
		reply(c, data, err)
	})
	gp.PUT("/cache-writes/:id/ignored", func(c *gin.Context) {
		id, ok := pathID(c, "id")
		var in struct {
			Ignored bool `json:"ignored"`
		}
		if !ok || !bind(c, &in) {
			return
		}
		reply(c, true, p.IgnoreCacheWrite(uint(id), in.Ignored))
	})
}

func pathID(c *gin.Context, name string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param(name), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "编号不对"})
		return 0, false
	}
	return id, true
}

func bind(c *gin.Context, in any) bool {
	if err := c.ShouldBindJSON(in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return false
	}
	return true
}
