package api

import (
	"compress/gzip"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/bejix/upstream-ops/backend/netq"
	"github.com/bejix/upstream-ops/backend/storage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const maxBatchBytes = 4 << 20 // 解压后

// registerNetqIngest 采集器上报。用单独的密钥，不走管理端登录。
func registerNetqIngest(r *gin.Engine, d *Deps) {
	if d.Netq == nil || d.NetqToken == "" {
		return
	}
	r.POST("/api/netq/ingest", func(c *gin.Context) {
		token, _ := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(token), []byte(d.NetqToken)) != 1 {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "bad token"})
			return
		}
		var body io.Reader = http.MaxBytesReader(c.Writer, c.Request.Body, maxBatchBytes)
		if c.GetHeader("Content-Encoding") == "gzip" {
			z, err := gzip.NewReader(body)
			if err != nil {
				fail(c, http.StatusBadRequest, err)
				return
			}
			body = io.LimitReader(z, maxBatchBytes)
		}
		var b netq.Batch
		if err := json.NewDecoder(body).Decode(&b); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		plan, err := d.Netq.Ingest(&b)
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, netq.ErrBadBatch) {
				status = http.StatusBadRequest
			}
			fail(c, status, err)
			return
		}
		c.JSON(http.StatusOK, plan)
	})
}

func registerNetq(g *gin.RouterGroup, d *Deps) {
	if d.Netq == nil {
		return
	}
	// 范围由页面给，超出的收到边界内
	span := func(c *gin.Context, name string, def, most int) int {
		n, err := strconv.Atoi(c.Query(name))
		if err != nil || n <= 0 {
			return def
		}
		return min(n, most)
	}
	reply := func(c *gin.Context, data any, err error) {
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": data})
	}
	gp := g.Group("/netq")
	gp.GET("/overview", func(c *gin.Context) {
		data, err := d.Netq.Overview(span(c, "hours", 24, 30*24))
		reply(c, data, err)
	})
	gp.GET("/timeline", func(c *gin.Context) {
		data, err := d.Netq.Timeline(span(c, "days", 7, 30), netq.Filter{ISP: c.Query("isp"), Province: c.Query("province"), Route: c.Query("route")})
		reply(c, data, err)
	})
	gp.GET("/users", func(c *gin.Context) {
		data, err := d.Netq.Users(span(c, "hours", 24, 30*24))
		reply(c, data, err)
	})
	gp.GET("/detail", func(c *gin.Context) {
		at, _ := strconv.ParseInt(c.Query("at"), 10, 64)
		data, err := d.Netq.Detail(span(c, "hours", 24, 30*24), netq.Pick{ISP: c.Query("isp"), Route: c.Query("route"), Person: c.Query("person"), At: at, Slowest: c.Query("sort") == "slow"})
		reply(c, data, err)
	})
	gp.GET("/checks", func(c *gin.Context) {
		data, err := d.Netq.Checks(span(c, "days", 14, 90))
		reply(c, data, err)
	})
	gp.GET("/check-settings", func(c *gin.Context) {
		data, err := d.Netq.CheckSettings()
		reply(c, data, err)
	})
	gp.PUT("/check-settings", func(c *gin.Context) {
		var in storage.NetqCheckSettings
		if err := c.ShouldBindJSON(&in); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		data, err := d.Netq.SaveCheckSettings(in)
		if input := (*netq.CheckInputError)(nil); errors.As(err, &input) {
			fail(c, http.StatusBadRequest, err)
			return
		}
		reply(c, data, err)
	})
	gp.POST("/check-command", func(c *gin.Context) {
		var in struct {
			UserID int64  `json:"user_id" binding:"required"`
			Email  string `json:"email"`
		}
		if err := c.ShouldBindJSON(&in); err != nil || in.UserID < 0 {
			fail(c, http.StatusBadRequest, errors.New("没有说给哪个用户"))
			return
		}
		data, err := d.Netq.CheckCommand(in.UserID, in.Email)
		if errors.Is(err, netq.ErrCheckOff) || errors.Is(err, netq.ErrCheckMany) {
			fail(c, http.StatusConflict, err)
			return
		}
		reply(c, data, err)
	})
	gp.GET("/probes", func(c *gin.Context) {
		data, err := d.Netq.Probes(span(c, "hours", 24, 30*24))
		reply(c, data, err)
	})
	gp.GET("/route", func(c *gin.Context) {
		data, err := d.Netq.TargetRoute(c.Query("target"))
		reply(c, data, err)
	})
	gp.GET("/incidents", func(c *gin.Context) {
		if c.Query("open") != "" {
			data, err := d.Netq.OpenIncidents()
			reply(c, data, err)
			return
		}
		data, err := d.Netq.Incidents(span(c, "limit", 50, 200))
		reply(c, data, err)
	})
	gp.GET("/incidents/:id/route", func(c *gin.Context) {
		id, err := strconv.ParseUint(c.Param("id"), 10, 32)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		data, err := d.Netq.IncidentRoute(uint(id))
		if errors.Is(err, gorm.ErrRecordNotFound) {
			fail(c, http.StatusNotFound, err)
			return
		}
		reply(c, data, err)
	})
}
