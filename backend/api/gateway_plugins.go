package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/bejix/upstream-ops/backend/gateway/plugin"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func listGatewayPlugins(c *gin.Context, d *Deps) {
	if d.Gateway.Plugins == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("插件不可用"))
		return
	}
	items, err := d.Gateway.Plugins.List()
	if err != nil {
		fail(c, http.StatusInternalServerError, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// saveGatewayPlugin 整体写入开关与绑定的上游。
func saveGatewayPlugin(c *gin.Context, d *Deps) {
	if d.Gateway.Plugins == nil {
		fail(c, http.StatusServiceUnavailable, errors.New("插件不可用"))
		return
	}
	var in struct {
		Enabled *bool           `json:"enabled" binding:"required"`
		Targets []plugin.Target `json:"targets"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	// 停用时不校验：绑定的上游已被删除也必须能关掉
	if *in.Enabled {
		for _, target := range in.Targets {
			if err := checkPluginTarget(d, target); err != nil {
				status := http.StatusInternalServerError
				if errors.Is(err, errUnknownPluginTarget) {
					status = http.StatusBadRequest
				}
				fail(c, status, err)
				return
			}
		}
	}
	switch err := d.Gateway.Plugins.Save(c.Param("id"), *in.Enabled, in.Targets); {
	case errors.Is(err, plugin.ErrNotFound):
		fail(c, http.StatusNotFound, err)
	case errors.Is(err, plugin.ErrNoTargets):
		fail(c, http.StatusBadRequest, err)
	case err != nil:
		fail(c, http.StatusInternalServerError, err)
	default:
		listGatewayPlugins(c, d)
	}
}

var errUnknownPluginTarget = errors.New("上游不存在")

func checkPluginTarget(d *Deps, target plugin.Target) error {
	var err error
	switch target.SourceKind {
	case storage.GatewayRouteSourceMonitor:
		_, err = d.Gateway.Channels.FindByID(target.SourceID)
	case storage.GatewayRouteSourceProvider:
		_, err = d.Gateway.Providers.FindByID(target.SourceID)
	default:
		err = gorm.ErrRecordNotFound
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("%w：%s #%d", errUnknownPluginTarget, target.SourceKind, target.SourceID)
	}
	return err
}
