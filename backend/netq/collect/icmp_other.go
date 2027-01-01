//go:build !linux

package collect

import (
	"context"
	"errors"
	"net/netip"
	"time"
)

type echo struct {
	from    netip.Addr
	rtt     time.Duration
	arrived bool
}

func ping(context.Context, netip.Addr, int, int, time.Duration, time.Duration) ([]echo, error) {
	return nil, errors.New("只支持 Linux")
}
