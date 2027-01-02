// gatewaysim 在本机演练网关调度：启动真正的 server 程序，接上可编排故障的假上游，
// 用多个模拟的 Codex 对话并发请求，对比不同版本、不同冷却设置下用户看到的结果。
//
// 不访问任何真实上游，也不读线上配置。用法见 docs/gateway-simulation.md。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

func main() {
	var (
		oldBin = flag.String("old", "", "对照用的旧版 server 程序；留空只跑新版")
		newBin = flag.String("new", "", "要验证的 server 程序")
		dbURL  = flag.String("db", "", "PostgreSQL 管理连接串；留空用 SQLite")
		redis  = flag.String("redis", "", "Redis 地址，如 redis://127.0.0.1:6379；留空用进程内存")
		only   = flag.String("only", "", "只跑名称包含该文字的场景")
		logDir = flag.String("logs", "", "保存 server 日志的目录")
	)
	flag.Parse()
	if *newBin == "" {
		fmt.Fprintln(os.Stderr, "need -new <server binary>")
		os.Exit(2)
	}
	variants := []*variant{
		{label: "新版·冷却关", bin: *newBin, isNew: true},
		{label: "新版·冷却开", bin: *newBin, isNew: true, cooldown: simCooldown},
	}
	if *oldBin != "" {
		variants = append([]*variant{
			{label: "旧版·冷却关", bin: *oldBin},
			{label: "旧版·冷却开", bin: *oldBin, cooldown: simCooldown},
		}, variants...)
	}
	var list []*scenario
	for _, s := range scenarios() {
		if strings.Contains(s.name, *only) {
			list = append(list, s)
		}
	}

	ctx := context.Background()
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-interrupted
		for _, v := range variants {
			v.stop()
		}
		os.Exit(130)
	}()
	for i, v := range variants {
		v.index = i
		if err := v.start(ctx, list, *dbURL, *redis, *logDir); err != nil {
			fmt.Fprintln(os.Stderr, "start", v.label, "failed:", err)
			os.Exit(2)
		}
		defer v.stop()
	}

	// 功能场景互不影响，同时跑；压测场景逐个跑，免得互相抢 CPU 影响耗时。
	began := time.Now()
	results := make(map[*scenario][]*report, len(list))
	for _, s := range list {
		results[s] = make([]*report, len(variants))
	}
	var wg sync.WaitGroup
	for _, s := range list {
		if s.load {
			continue
		}
		for i, v := range variants {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results[s][i] = s.execute(v)
			}()
		}
	}
	wg.Wait()
	fmt.Fprintf(os.Stderr, "功能场景完成，用时 %s\n", time.Since(began).Round(time.Second))
	for _, s := range list {
		if s.load {
			for i, v := range variants {
				results[s][i] = s.execute(v)
			}
			fmt.Fprintf(os.Stderr, "%s 完成，累计 %s\n", s.name, time.Since(began).Round(time.Second))
		}
	}

	failed := 0
	for _, s := range list {
		fmt.Printf("\n## %s\n%s\n", s.name, s.what)
		for i, v := range variants {
			r := results[s][i]
			mark := "对照"
			if v.isNew {
				mark = "通过"
				if len(r.problems) > 0 {
					mark = "失败"
					failed++
				}
			}
			fmt.Printf("  [%s] %s  %s\n", mark, v.label, strings.Join(r.lines, " | "))
			for _, p := range r.problems {
				fmt.Printf("         不符合预期：%s\n", p)
			}
		}
	}
	fmt.Println()
	if failed > 0 {
		fmt.Printf("新版有 %d 项不符合预期\n", failed)
		for _, v := range variants {
			v.stop()
		}
		os.Exit(1)
	}
	fmt.Println("新版全部符合预期")
}

// 时间缩短以便快速跑完：首字超时 60s→1s，上游挂死 423s→4s，冷却 30s→3s。
const (
	simFirstToken = 1
	simStall      = 4 * time.Second
	simCooldown   = 3
)
