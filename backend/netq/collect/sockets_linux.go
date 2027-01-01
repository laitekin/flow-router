package collect

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	sockDiagByFamily = 20
	inetDiagInfo     = 2
	diagMsgLen       = 72 // struct inet_diag_msg
)

// readSockets 问内核要本机 port 端口上正在用的连接和它们的 TCP 状态。只读，不需要特权。
func readSockets(port uint16) ([]socket, error) {
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.NETLINK_SOCK_DIAG)
	if err != nil {
		return nil, err
	}
	defer unix.Close(fd)
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 2}); err != nil {
		return nil, err
	}
	var out []socket
	for _, family := range []uint8{unix.AF_INET, unix.AF_INET6} {
		if out, err = dumpFamily(fd, family, port, out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func dumpFamily(fd int, family uint8, port uint16, out []socket) ([]socket, error) {
	// nlmsghdr + inet_diag_req_v2
	req := make([]byte, 16+56)
	binary.NativeEndian.PutUint32(req[0:], uint32(len(req)))
	binary.NativeEndian.PutUint16(req[4:], sockDiagByFamily)
	binary.NativeEndian.PutUint16(req[6:], unix.NLM_F_REQUEST|unix.NLM_F_DUMP)
	req[16], req[17], req[18] = family, unix.IPPROTO_TCP, 1<<(inetDiagInfo-1)
	// 已建立、正在关闭的都要，不要监听和 TIME_WAIT
	binary.NativeEndian.PutUint32(req[20:], 1<<1|1<<4|1<<5|1<<8|1<<9)
	binary.BigEndian.PutUint16(req[24:], port)
	if err := unix.Sendto(fd, req, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, err
	}
	buf := make([]byte, 64<<10)
	for {
		n, _, err := unix.Recvfrom(fd, buf, 0)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return nil, err
		}
		for msg := buf[:n]; len(msg) >= 16; {
			size := int(binary.NativeEndian.Uint32(msg))
			if size < 16 || size > len(msg) {
				return nil, errors.New("netlink: bad message")
			}
			switch kind := binary.NativeEndian.Uint16(msg[4:]); kind {
			case unix.NLMSG_DONE:
				return out, nil
			case unix.NLMSG_ERROR:
				return nil, fmt.Errorf("netlink: %w", unix.Errno(-int32(binary.NativeEndian.Uint32(msg[16:]))))
			case sockDiagByFamily:
				if s, ok := parseDiag(msg[16:size]); ok {
					out = append(out, s)
				}
			}
			msg = msg[min(len(msg), (size+3)&^3):]
		}
	}
}

func parseDiag(b []byte) (s socket, ok bool) {
	if len(b) < diagMsgLen {
		return s, false
	}
	// id：sport dport src[16] dst[16] if cookie[2]，从第 4 字节开始
	width := 16
	if b[0] == unix.AF_INET {
		width = 4
	}
	addr, _ := netip.AddrFromSlice(b[24 : 24+width])
	s.peer = netip.AddrPortFrom(addr.Unmap(), binary.BigEndian.Uint16(b[6:]))
	s.cookie = binary.NativeEndian.Uint64(b[44:])
	for attrs := b[diagMsgLen:]; len(attrs) >= 4; {
		size := int(binary.NativeEndian.Uint16(attrs))
		if size < 4 || size > len(attrs) {
			break
		}
		if binary.NativeEndian.Uint16(attrs[2:]) == inetDiagInfo {
			// 内核版本不同长度也不同，缺的部分留零
			var info unix.TCPInfo
			copy(unsafe.Slice((*byte)(unsafe.Pointer(&info)), unsafe.Sizeof(info)), attrs[4:size])
			s.point = point{rtt: float64(info.Rtt) / 1000, jitter: float64(info.Rttvar) / 1000, min: float64(info.Min_rtt) / 1000,
				segs: int64(info.Data_segs_out), retrans: int64(info.Total_retrans)}
			if info.Min_rtt == ^uint32(0) {
				s.point.min = 0
			}
			ok = true
		}
		attrs = attrs[min(len(attrs), (size+3)&^3):]
	}
	return s, ok && s.point.rtt > 0
}
