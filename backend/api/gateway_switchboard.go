package api

import (
	"errors"
	"net/http"

	"github.com/bejix/upstream-ops/backend/gateway"
	"github.com/bejix/upstream-ops/backend/plaza"
	"github.com/gin-gonic/gin"
)

func registerSwitchboard(gp *gin.RouterGroup, d *Deps) {
	gp.GET("/switchboard", func(c *gin.Context) {
		board, err := d.Gateway.Switchboard(c.Request.Context())
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": board})
	})
	gp.GET("/switchboard/sub2api", func(c *gin.Context) { switchboardSub2API(c, d) })
	gp.POST("/switchboard/check", func(c *gin.Context) {
		var in gateway.SwitchCheckInput
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := d.Gateway.CheckSwitchLine(c.Request.Context(), in)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": result})
	})
	gp.POST("/switchboard/apply", func(c *gin.Context) {
		var in struct {
			Groups []gateway.SwitchApplyGroup `json:"groups"`
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := d.Gateway.ApplySwitchboard(c.Request.Context(), in.Groups); err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, gateway.ErrSwitchConflict) {
				status = http.StatusConflict
			}
			fail(c, status, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
}

// switchboardSub2API 每个网关组供给哪些 sub2api 分组。单独一个接口：sub2api 慢或没连接时，接线台照常能用。
func switchboardSub2API(c *gin.Context, d *Deps) {
	out := map[uint][]plaza.GatewayUse{}
	if d.Plaza == nil {
		c.JSON(http.StatusOK, gin.H{"data": out})
		return
	}
	uses, err := d.Plaza.GatewayUses(c.Request.Context())
	if errors.Is(err, plaza.ErrNotConfigured) {
		c.JSON(http.StatusOK, gin.H{"data": out})
		return
	}
	if err != nil {
		fail(c, http.StatusBadGateway, err)
		return
	}
	keys, err := d.Gateway.Keys.List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	groupOf := map[uint]uint{}
	for i := range keys {
		groupOf[keys[i].ID] = keys[i].GroupID
	}
	for _, use := range uses {
		group := groupOf[use.KeyID]
		if group == 0 {
			continue
		}
		dup := false
		for _, have := range out[group] {
			dup = dup || have.GroupID == use.GroupID
		}
		if !dup {
			out[group] = append(out[group], use)
		}
	}
	c.JSON(http.StatusOK, gin.H{"data": out})
}
