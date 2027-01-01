package api

import (
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/bejix/upstream-ops/backend/netq"
	"github.com/bejix/upstream-ops/backend/plaza"
	"github.com/gin-gonic/gin"
)

const maxCheckBytes = 32 << 10

// registerLineCheck 从用户那边测线路：门户网页自动测的，和用户跑诊断命令测的。
// 门户在 /bff/line-check 下把请求转到这里。除了跑脚本的两个接口（凭编号），都要登录。
func registerLineCheck(r *gin.Engine, d *Deps) {
	if d.Netq == nil || d.Plaza == nil {
		return
	}
	g := r.Group("/public/line-check")
	g.Use(newIPLimiter(60, time.Minute).limit, func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxCheckBytes)
	})
	answer := func(c *gin.Context, data any, err error) {
		status := http.StatusOK
		switch {
		case err == nil:
			c.JSON(status, gin.H{"code": 0, "message": "ok", "data": data})
			return
		case errors.Is(err, plaza.ErrNotSignedIn):
			status = http.StatusUnauthorized
		case errors.Is(err, netq.ErrCheckOff):
			status = http.StatusNotFound
		case errors.Is(err, netq.ErrCheckMany):
			status = http.StatusTooManyRequests
		case errors.Is(err, netq.ErrBadCheck):
			status = http.StatusBadRequest
		default:
			if d.Log != nil {
				d.Log.Warn("line check", "err", err)
			}
			status, err = http.StatusServiceUnavailable, errors.New("暂时用不了，请稍后再试")
		}
		c.JSON(status, gin.H{"code": status, "message": err.Error()})
	}
	signedIn := func(h func(c *gin.Context, who *plaza.Person) (any, error)) gin.HandlerFunc {
		return func(c *gin.Context) {
			c.Header("Vary", "Authorization")
			who, err := d.Plaza.Whoami(c.Request.Context(), c.GetHeader("Authorization"))
			if err != nil {
				answer(c, nil, err)
				return
			}
			data, err := h(c, who)
			answer(c, data, err)
		}
	}
	g.GET("/plan", signedIn(func(*gin.Context, *plaza.Person) (any, error) { return d.Netq.CheckPlan() }))
	g.POST("/result", signedIn(func(c *gin.Context, who *plaza.Person) (any, error) {
		var in struct {
			netq.CheckDetail
			Colo string `json:"colo"`
		}
		if c.ShouldBindJSON(&in) != nil {
			return nil, netq.ErrBadCheck
		}
		return nil, d.Netq.WebCheck(who.ID, who.Email, visitorIP(c), in.Colo, &in.CheckDetail)
	}))
	g.POST("/command", signedIn(func(_ *gin.Context, who *plaza.Person) (any, error) { return d.Netq.CheckCommand(who.ID, who.Email) }))

	// 下面两个给命令行用，回纯文本
	say := func(c *gin.Context, text string, err error) {
		switch {
		case err == nil:
		case errors.Is(err, netq.ErrBadCode), errors.Is(err, netq.ErrCheckOff), errors.Is(err, netq.ErrBadCheck):
			text = err.Error()
		default:
			if d.Log != nil {
				d.Log.Warn("line check command", "err", err)
			}
			text = "暂时用不了，请稍后再试"
		}
		c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte(text))
	}
	g.GET("/run/:file", func(c *gin.Context) {
		code, kind, _ := strings.Cut(c.Param("file"), ".")
		text, err := d.Netq.CheckScript(code, kind)
		if err != nil {
			reason := "暂时用不了，请稍后再试"
			if errors.Is(err, netq.ErrBadCode) || errors.Is(err, netq.ErrCheckOff) {
				reason = err.Error()
			} else if d.Log != nil {
				d.Log.Warn("line check script", "err", err)
			}
			// 这段会直接交给 shell 或 PowerShell 执行，所以原因也写成一句能执行的。两边都认 echo 加单引号
			text = "echo '" + reason + "'\n"
		}
		say(c, text, nil)
	})
	g.POST("/run/:file", func(c *gin.Context) {
		body, err := io.ReadAll(c.Request.Body)
		if err != nil {
			say(c, "", netq.ErrBadCheck)
			return
		}
		text, err := d.Netq.CommandCheck(c.Param("file"), visitorIP(c), string(body))
		say(c, text, err)
	})
}

// visitorIP 用户自己的地址。门户前面是 EdgeOne，它把用户地址放在 EO-Connecting-IP 里；没有就看 Caddy 给的。
// 这个头可以伪造，但只影响他自己这一条测速算在哪个省，不用来做任何权限判断。
func visitorIP(c *gin.Context) string {
	for _, raw := range []string{c.GetHeader("Eo-Connecting-Ip"), c.GetHeader("X-Real-IP"), c.RemoteIP()} {
		if a, err := netip.ParseAddr(strings.TrimSpace(raw)); err == nil {
			return a.Unmap().String()
		}
	}
	return ""
}

// ipLimiter 每个地址一段时间内最多几次。只挡乱试编号的，放在内存里就够。
type ipLimiter struct {
	most int
	per  time.Duration
	mu   sync.Mutex
	from time.Time
	seen map[string]int
}

func newIPLimiter(most int, per time.Duration) *ipLimiter {
	return &ipLimiter{most: most, per: per, seen: map[string]int{}}
}

func (l *ipLimiter) limit(c *gin.Context) {
	l.mu.Lock()
	if now := time.Now(); now.Sub(l.from) >= l.per {
		l.from, l.seen = now, map[string]int{}
	}
	ip := visitorIP(c)
	l.seen[ip]++
	over := l.seen[ip] > l.most
	l.mu.Unlock()
	if over {
		c.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{"code": 429, "message": "太频繁了，等一分钟再试"})
	}
}
