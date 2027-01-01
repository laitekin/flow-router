//go:build !linux

package collect

import "errors"

func readSockets(uint16) ([]socket, error) { return nil, errors.New("只支持 Linux") }
