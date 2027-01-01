package plaza

import (
	"cmp"
	"context"
	"time"
)

// UsageRef 一次请求是谁发的、从哪个 IP 来、等了多久才出第一个字。
type UsageRef struct {
	UserID       int64
	Email        string
	IP           string
	EndedAt      time.Time
	OutputTokens int
	FirstTokenMS *int64
}

// UsageFeed 某个时间以来全部分组的请求。没连接 sub2api 时返回 ErrNotConfigured。
func (s *Service) UsageFeed(ctx context.Context, since time.Time) ([]UsageRef, error) {
	rows, err := s.usageSince(ctx, 0, since)
	if err != nil {
		return nil, err
	}
	out := make([]UsageRef, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		out = append(out, UsageRef{UserID: r.UserID, Email: cmp.Or(r.User.Email, r.User.Username), IP: r.IPAddress, EndedAt: r.CreatedAt, OutputTokens: r.OutputTokens, FirstTokenMS: r.FirstTokenMS})
	}
	return out, nil
}
