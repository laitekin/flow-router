package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/bejix/upstream-ops/backend/plaza"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
)

// registerSub2APISite 管理你自己的 sub2api（登录后可用）。
func registerSub2APISite(g *gin.RouterGroup, d *Deps) {
	if d.Plaza == nil {
		return
	}
	gp := g.Group("/sub2api")
	gp.GET("/site", func(c *gin.Context) {
		site, err := d.Plaza.Site()
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": site})
	})
	gp.PUT("/site", func(c *gin.Context) {
		var in struct {
			BaseURL  string `json:"base_url" binding:"required"`
			AdminKey string `json:"admin_key"`
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		site, err := d.Plaza.Connect(c.Request.Context(), in.BaseURL, in.AdminKey)
		if err != nil {
			failPlaza(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": site})
	})
	gp.DELETE("/site", func(c *gin.Context) {
		if err := d.Plaza.Disconnect(); err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	gp.GET("/overview", func(c *gin.Context) {
		view, err := d.Plaza.Overview(c.Request.Context(), c.Query("refresh") == "1")
		if err != nil {
			failPlaza(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": view})
	})
	gp.POST("/changes/preview", func(c *gin.Context) {
		var in plaza.Edits
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		view, err := d.Plaza.Preview(c.Request.Context(), in)
		if err != nil {
			failPlaza(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": view})
	})
	gp.POST("/changes", func(c *gin.Context) {
		var in struct {
			Edits       plaza.Edits `json:"edits"`
			Fingerprint string      `json:"fingerprint" binding:"required"`
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		change, err := d.Plaza.Apply(c.Request.Context(), in.Edits, in.Fingerprint)
		if err != nil {
			failPlaza(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": change})
	})
	gp.GET("/changes", func(c *gin.Context) {
		list, err := d.Plaza.Changes()
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": list})
	})
	gp.POST("/changes/:id/revert", func(c *gin.Context) {
		id, err := uintParam(c, "id")
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		change, err := d.Plaza.Revert(c.Request.Context(), id)
		if err != nil {
			failPlaza(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": change})
	})
	gp.GET("/profit", func(c *gin.Context) {
		days, err := strconv.Atoi(c.DefaultQuery("days", "7"))
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		view, err := d.Plaza.Profit(c.Request.Context(), days, c.Query("tz"))
		if err != nil {
			failPlaza(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": view})
	})
	gp.GET("/cost-settings", func(c *gin.Context) {
		view, err := d.Plaza.CostSettings(c.Request.Context())
		if err != nil {
			failPlaza(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": view})
	})
	gp.PUT("/cost-settings", func(c *gin.Context) {
		var in struct {
			CreditPrice float64                     `json:"credit_price"`
			Sources     []storage.Sub2APICostSource `json:"sources"`
		}
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := d.Plaza.SaveCostSettings(in.CreditPrice, in.Sources); err != nil {
			failPlaza(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": true})
	})
	gp.PUT("/vendors", func(c *gin.Context) {
		var in []storage.PlazaVendor
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := d.Plaza.SaveVendors(in); err != nil {
			failPlaza(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
}

// registerPublicPlaza 给门户网站的模型广场，不需要登录。
// 响应格式与 sub2api 的接口一致（code / message / data），门户可以直接替换数据源。
func registerPublicPlaza(r *gin.Engine, d *Deps) {
	if d.Plaza == nil {
		return
	}
	r.GET("/public/model-plaza", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Header("Vary", "Authorization, Accept-Language")
		data, err := d.Plaza.Public(c.Request.Context(), c.GetHeader("Authorization"), c.GetHeader("Accept-Language"))
		if err != nil {
			// 原因只写日志，不告诉访客；门户收到非 200 会改用 sub2api 自带的广场
			if !errors.Is(err, plaza.ErrNotConfigured) && d.Log != nil {
				d.Log.Warn("public model plaza unavailable", "err", err)
			}
			c.JSON(http.StatusServiceUnavailable, gin.H{"code": 503, "message": "模型广场暂时不可用"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"code": 0, "message": "success", "data": data})
	})
}

func failPlaza(c *gin.Context, err error) {
	var input *plaza.InputError
	switch {
	case errors.As(err, &input):
		fail(c, http.StatusBadRequest, err)
	case errors.Is(err, plaza.ErrNotConfigured), errors.Is(err, plaza.ErrChanged):
		fail(c, http.StatusConflict, err)
	default:
		fail(c, http.StatusBadGateway, err)
	}
}
