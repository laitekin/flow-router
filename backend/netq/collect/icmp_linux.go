package collect

import (
	"context"
	"encoding/binary"
	"errors"
	"net/netip"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

// echo 一个探测包的结果。
type echo struct {
	from    netip.Addr // 谁回的；没人回时无效
	rtt     time.Duration
	arrived bool // 是目标自己回的，不是路上的路由器
}

// ping 向 addr 发 count 个包，每隔 gap 一个，最后一个发出后最多等 wait。ttl 大于 0 时包只能走这么多跳。
//
// 用的是内核的 ping 套接字，不需要特权；路上的路由器说「跳数用完了」会进错误队列，从那里读出是谁说的。
func ping(ctx context.Context, addr netip.Addr, ttl, count int, gap, wait time.Duration) ([]echo, error) {
	if !addr.Is4() {
		return nil, errors.New("只支持 IPv4 目标")
	}
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, unix.IPPROTO_ICMP)
	if err != nil {
		return nil, err
	}
	if err := unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_RECVERR, 1); err != nil {
		unix.Close(fd)
		return nil, err
	}
	if ttl > 0 {
		if err := unix.SetsockoptInt(fd, unix.IPPROTO_IP, unix.IP_TTL, ttl); err != nil {
			unix.Close(fd)
			return nil, err
		}
	}
	// 交给 Go 的网络轮询来等，不占系统线程：追踪路由时几十个一起等，线程数会撞上 systemd 的上限
	f := os.NewFile(uintptr(fd), "icmp")
	defer f.Close()
	conn, err := f.SyscallConn()
	if err != nil {
		return nil, err
	}
	to := &unix.SockaddrInet4{Addr: addr.As4()}
	out, sentAt := make([]echo, count), make([]time.Time, count)
	sent, got := 0, 0
	next := time.Now()
	var deadline time.Time
	for {
		now := time.Now()
		if sent < count && !now.Before(next) {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			packet := make([]byte, 40)
			packet[0] = 8 // echo request；编号和校验和由内核填
			binary.BigEndian.PutUint16(packet[6:], uint16(sent+1))
			sentAt[sent] = now
			// 发不出去（比如没有路由）就当这个包丢了
			_ = conn.Control(func(fd uintptr) { _ = unix.Sendto(int(fd), packet, 0, to) })
			sent++
			next = next.Add(gap)
			deadline = now.Add(wait)
		}
		if sent == count && (got == count || !now.Before(deadline)) {
			return out, nil
		}
		until := deadline
		if sent < count {
			until = next
		}
		if err := f.SetReadDeadline(until); err != nil {
			return nil, err
		}
		err := conn.Read(func(fd uintptr) bool {
			read := false
			for {
				seq, e, ok := receive(int(fd))
				if !ok {
					return read
				}
				read = true
				if seq >= 1 && seq <= sent && !out[seq-1].from.IsValid() && e.from.IsValid() {
					e.rtt = time.Since(sentAt[seq-1])
					out[seq-1] = e
					got++
				}
			}
		})
		if err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
			return nil, err
		}
	}
}

// receive 读一个回应：先看错误队列（路由器回的），再看正常的（目标回的）。
func receive(fd int) (seq int, e echo, ok bool) {
	data, oob := make([]byte, 512), make([]byte, 512)
	if n, oobn, _, _, err := unix.Recvmsg(fd, data, oob, unix.MSG_ERRQUEUE|unix.MSG_DONTWAIT); err == nil {
		// 内容是我们发出的那个 ICMP 包的开头
		if n < 8 {
			return 0, e, true
		}
		return int(binary.BigEndian.Uint16(data[6:])), echo{from: offender(oob[:oobn])}, true
	}
	n, from, err := unix.Recvfrom(fd, data, unix.MSG_DONTWAIT)
	if err != nil || n < 8 || data[0] != 0 {
		return 0, e, err == nil
	}
	sa, is4 := from.(*unix.SockaddrInet4)
	if !is4 {
		return 0, e, true
	}
	return int(binary.BigEndian.Uint16(data[6:])), echo{from: netip.AddrFrom4(sa.Addr), arrived: true}, true
}

// offender 错误是哪个路由器报的。结构是 sock_extended_err（16 字节）后面跟一个 sockaddr_in。
func offender(oob []byte) netip.Addr {
	list, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return netip.Addr{}
	}
	for _, m := range list {
		if m.Header.Level == unix.IPPROTO_IP && m.Header.Type == unix.IP_RECVERR && len(m.Data) >= 24 &&
			binary.NativeEndian.Uint16(m.Data[16:]) == unix.AF_INET {
			a := netip.AddrFrom4([4]byte(m.Data[20:24]))
			if !a.IsUnspecified() {
				return a
			}
		}
	}
	return netip.Addr{}
}
