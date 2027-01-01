package plaza

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"sync"
	"time"
)

// ErrNotSignedIn 登录信息没有或过期了。
var ErrNotSignedIn = errors.New("请先登录")

// Person 门户里登录着的人。
type Person struct {
	ID    int64
	Email string
}

type whoamiCache struct {
	mu   sync.Mutex
	seen map[[32]byte]cachedPerson
}

type cachedPerson struct {
	Person
	until time.Time
}

const whoamiFor = time.Minute

// Whoami 拿用户自己的登录信息问 sub2api 他是谁。是谁只信 sub2api 的回答，不信请求里写的。
func (s *Service) Whoami(ctx context.Context, authorization string) (*Person, error) {
	if !strings.HasPrefix(authorization, "Bearer ") || len(authorization) < 16 {
		return nil, ErrNotSignedIn
	}
	key, now := sha256.Sum256([]byte(authorization)), s.now()
	s.whoami.mu.Lock()
	hit, ok := s.whoami.seen[key]
	s.whoami.mu.Unlock()
	if ok && now.Before(hit.until) {
		return &hit.Person, nil
	}
	c, err := s.client()
	if err != nil {
		return nil, err
	}
	var me struct {
		ID       int64  `json:"id"`
		Email    string `json:"email"`
		Username string `json:"username"`
		Status   string `json:"status"`
	}
	if err := c.user(ctx, "/auth/me", authorization, &me); err != nil {
		var status *statusError
		if errors.As(err, &status) && status.status < 500 {
			return nil, ErrNotSignedIn
		}
		return nil, err
	}
	if me.ID <= 0 || me.Status == "disabled" {
		return nil, ErrNotSignedIn
	}
	p := Person{ID: me.ID, Email: cmp.Or(me.Email, me.Username)}
	s.whoami.mu.Lock()
	defer s.whoami.mu.Unlock()
	if s.whoami.seen == nil || len(s.whoami.seen) > 2000 {
		s.whoami.seen = map[[32]byte]cachedPerson{}
	}
	s.whoami.seen[key] = cachedPerson{p, now.Add(whoamiFor)}
	return &p, nil
}
