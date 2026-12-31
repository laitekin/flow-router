package api

import (
	"errors"
	"net/http"

	"github.com/bejix/upstream-ops/backend/gateway/plugin"
	"github.com/gin-gonic/gin"
)

// 上传的代码能看到请求内容，也能联网，所以装卸代码要求开启后台登录：
// 没开登录时整个管理接口都不鉴权，等于谁都能上传。
var errPluginNeedsAuth = errors.New("上传插件前请先开启后台登录（AUTH_ENABLED=true）")

func registerGatewayPlugins(gp *gin.RouterGroup, d *Deps) {
	if d.Gateway.Plugins == nil {
		return
	}
	pg := gp.Group("/plugins")
	pg.GET("", func(c *gin.Context) { listGatewayPlugins(c, d) })
	pg.GET("/guide", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"text": plugin.Guide}) })
	pg.PUT("/:id", func(c *gin.Context) { saveGatewayPlugin(c, d) })
	pg.GET("/:id/revisions", func(c *gin.Context) { listGatewayPluginRevisions(c, d) })
	pg.GET("/:id/revisions/:revision", func(c *gin.Context) { getGatewayPluginRevision(c, d) })

	code := pg.Group("", func(c *gin.Context) {
		if d.Runtime == nil || d.Runtime.CurrentAuth() == nil {
			fail(c, http.StatusForbidden, errPluginNeedsAuth)
			c.Abort()
		}
	})
	code.POST("/check", func(c *gin.Context) { checkGatewayPlugin(c, d) })
	code.POST("", func(c *gin.Context) { installGatewayPlugin(c, d) })
	code.POST("/:id/revisions/:revision/activate", func(c *gin.Context) { activateGatewayPluginRevision(c, d) })
	code.DELETE("/:id", func(c *gin.Context) { deleteGatewayPlugin(c, d) })
}

func failPlugin(c *gin.Context, err error) {
	var invalid *plugin.InvalidError
	switch {
	case errors.Is(err, plugin.ErrNotFound):
		fail(c, http.StatusNotFound, err)
	case errors.As(err, &invalid), errors.Is(err, plugin.ErrBuiltin):
		fail(c, http.StatusBadRequest, err)
	default:
		fail(c, http.StatusInternalServerError, err)
	}
}

func listGatewayPlugins(c *gin.Context, d *Deps) {
	items, err := d.Gateway.Plugins.List()
	if err != nil {
		failPlugin(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// saveGatewayPlugin 写入开关和范围；带 config 时一并更新配置。
func saveGatewayPlugin(c *gin.Context, d *Deps) {
	var in struct {
		Enabled  *bool            `json:"enabled" binding:"required"`
		Bindings []plugin.Binding `json:"bindings"`
		Config   map[string]any   `json:"config"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := d.Gateway.Plugins.Save(c.Param("id"), plugin.Settings{Enabled: *in.Enabled, Bindings: in.Bindings, Config: in.Config}); err != nil {
		failPlugin(c, err)
		return
	}
	listGatewayPlugins(c, d)
}

func pluginSource(c *gin.Context) (string, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4*plugin.ScriptMaxBytes)
	var in struct {
		Source string `json:"source" binding:"required"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return "", false
	}
	return in.Source, true
}

func checkGatewayPlugin(c *gin.Context, d *Deps) {
	source, ok := pluginSource(c)
	if !ok {
		return
	}
	result, err := d.Gateway.Plugins.Check(source)
	if err != nil {
		failPlugin(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func installGatewayPlugin(c *gin.Context, d *Deps) {
	source, ok := pluginSource(c)
	if !ok {
		return
	}
	if _, err := d.Gateway.Plugins.Install(source); err != nil {
		failPlugin(c, err)
		return
	}
	listGatewayPlugins(c, d)
}

func listGatewayPluginRevisions(c *gin.Context, d *Deps) {
	items, err := d.Gateway.Plugins.Revisions(c.Param("id"))
	if err != nil {
		failPlugin(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func getGatewayPluginRevision(c *gin.Context, d *Deps) {
	revision, err := parseUintParam(c, "revision")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	item, err := d.Gateway.Plugins.Revision(c.Param("id"), revision)
	if err != nil {
		failPlugin(c, err)
		return
	}
	c.JSON(http.StatusOK, item)
}

func activateGatewayPluginRevision(c *gin.Context, d *Deps) {
	revision, err := parseUintParam(c, "revision")
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	if err := d.Gateway.Plugins.Activate(c.Param("id"), revision); err != nil {
		failPlugin(c, err)
		return
	}
	listGatewayPlugins(c, d)
}

func deleteGatewayPlugin(c *gin.Context, d *Deps) {
	if err := d.Gateway.Plugins.Delete(c.Param("id")); err != nil {
		failPlugin(c, err)
		return
	}
	listGatewayPlugins(c, d)
}
