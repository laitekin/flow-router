package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type scenario struct {
	name          string
	what          string
	pools         int
	failoverOn4xx bool
	load          bool // 压测场景，单独跑
	run           func(sc *scene, r *report)
}

// report 一个场景的结果：lines 给人看，problems 是不符合预期的地方（只对新版判定）。
type report struct {
	lines    []string
	problems []string
}

func (r *report) say(format string, args ...any) {
	r.lines = append(r.lines, fmt.Sprintf(format, args...))
}

func (r *report) want(ok bool, format string, args ...any) {
	if !ok {
		r.problems = append(r.problems, fmt.Sprintf(format, args...))
	}
}

func (s *scenario) execute(v *variant) *report {
	sc, r := v.scenes[s], &report{}
	s.run(sc, r)
	sc.mu.Lock()
	defer sc.mu.Unlock()
	for _, o := range sc.all {
		if o.broken != "" {
			r.want(false, "回复损坏：%s", o.broken)
			break
		}
	}
	return r
}

func sec(d time.Duration) string { return fmt.Sprintf("%.1f 秒", d.Seconds()) }
func ms(d time.Duration) string  { return fmt.Sprintf("%d 毫秒", d.Milliseconds()) }

// crowdResult 一群用户同时聊天的汇总。
type crowdResult struct {
	turns, failures, gaveUp int
	cached                  int
	first                   []time.Duration
	byPool                  map[string]int
}

func (c crowdResult) cachePct() float64 { return 100 * float64(c.cached) / float64(max(1, c.turns)) }

// crowd 让 users 段对话同时各聊 turns 轮，失败像 Codex 一样重试，每轮最多发 tries 次。
func crowd(sc *scene, users, turns int, think time.Duration, tries int) crowdResult {
	res := crowdResult{byPool: map[string]int{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for range users {
		c := sc.talk()
		wg.Add(1)
		go func() {
			defer wg.Done()
			for turn := range turns {
				start := time.Now()
				out, failures, _ := c.ask(fmt.Sprintf("turn %d", turn), tries)
				waited := time.Since(start) - out.total + out.first
				mu.Lock()
				res.turns++
				res.failures += failures
				if !out.ok {
					res.gaveUp++
				} else {
					res.byPool[out.pool]++
					res.first = append(res.first, waited)
				}
				if out.cached {
					res.cached++
				}
				mu.Unlock()
				time.Sleep(think)
			}
		}()
	}
	wg.Wait()
	return res
}

func hits(p *pool) int { return int(p.hits.Load()) }

func scenarios() []*scenario {
	bg := context.Background()
	return []*scenario{
		{
			name: "事故重演", pools: 2,
			what: "主线偶发没声音，对话切到备线；随后备线只回空开头就挂死，用户不停重试。",
			run: func(sc *scene, r *report) {
				a, b := sc.pools[0], sc.pools[1]
				c := sc.talk()
				c.ask("turn 1", 1)
				a.set(once(1, silent, answer))
				moved, _, _ := c.ask("turn 2", 1)
				r.want(moved.pool == "B", "前提不成立：对话没有切到备线")
				b.set(stallAfterCreated)
				before := hits(b)
				out, failures, took := c.ask("turn 3", 6)
				r.say("用户等了 %s", sec(took))
				r.say("看到 %d 次失败", failures)
				r.say("坏线路被打 %d 次", hits(b)-before)
				r.say("最终%s", map[bool]string{true: "成功", false: "仍失败"}[out.ok])
				r.want(out.ok && failures == 0, "用户应当无感切走")
				r.want(took < 3*time.Second, "等待过长")
				_, _, took = c.ask("turn 4", 1)
				r.want(hits(b)-before == 1, "下一轮又回到了坏线路")
				r.want(took < time.Second, "下一轮没有恢复正常速度")
			},
		},
		{
			name: "主线突然报错", pools: 2,
			what: "12 个用户正在聊，主线中途开始一直回 503。",
			run: func(sc *scene, r *report) {
				a := sc.pools[0]
				var at atomic.Int64
				time.AfterFunc(500*time.Millisecond, func() { at.Store(a.hits.Load()); a.set(status(503, "down")) })
				res := crowd(sc, 12, 15, 30*time.Millisecond, 6)
				wasted := int(a.hits.Load() - at.Load())
				r.say("用户看到 %d 次失败", res.failures)
				r.say("故障后仍打到坏线路 %d 次", wasted)
				r.say("首字 p95 %s", ms(percentile(res.first, .95)))
				r.want(res.failures == 0, "用户不应看到失败")
				if sc.cooldown > 0 {
					r.want(wasted <= 30, "冷却没有挡住坏线路")
				}
			},
		},
		{
			name: "主线突然挂死", pools: 2,
			what: "12 个用户正在聊，主线中途开始只回空开头、不出字；每轮失败最多重试 1 次。",
			run: func(sc *scene, r *report) {
				a := sc.pools[0]
				time.AfterFunc(500*time.Millisecond, func() { a.set(stallAfterCreated) })
				res := crowd(sc, 12, 5, 250*time.Millisecond, 2)
				r.say("用户看到 %d 次失败", res.failures)
				r.say("放弃 %d 轮", res.gaveUp)
				r.say("首字 p95 %s", ms(percentile(res.first, .95)))
				r.want(res.failures == 0, "用户不应看到失败")
				r.want(percentile(res.first, .99) < 3*time.Second, "有人等了太久")
			},
		},
		{
			name: "单线路抖一下", pools: 1,
			what: "只有一条线路的组（现在的 GPT 组），上游报错一次后立刻恢复。",
			run: func(sc *scene, r *report) {
				sc.pools[0].set(once(1, status(503, "blip"), answer))
				sc.talk().ask("hit the blip", 1)
				start, failures := time.Now(), 0
				for time.Since(start) < 5*time.Second {
					if out, _, _ := sc.talk().ask("hi", 1); out.ok {
						break
					}
					failures++
					time.Sleep(200 * time.Millisecond)
				}
				r.say("上游恢复后仍中断 %s", sec(time.Since(start)))
				r.say("误伤 %d 个请求", failures)
				r.want(failures == 0, "上游已恢复，不应再拒绝用户")
			},
		},
		{
			name: "有人发坏请求", pools: 2, failoverOn4xx: true,
			what: "一个用户连发 3 个参数错误的请求，随后 8 个正常用户进来。",
			run: func(sc *scene, r *report) {
				sc.pools[0].set(rejectBad)
				sc.pools[1].set(rejectBad)
				for range 3 {
					sc.talk().ask("BAD", 1)
				}
				diverted := 0
				for range 8 {
					if out, _, _ := sc.talk().ask("hi", 1); out.pool != "A" {
						diverted++
					}
				}
				r.say("正常用户被赶到备线 %d/8", diverted)
				r.want(diverted == 0, "一个人的坏请求影响了别人")
			},
		},
		{
			name: "只慢一次", pools: 2,
			what: "主线有一个请求没声音，之后都正常。",
			run: func(sc *scene, r *report) {
				sc.pools[0].set(once(1, silent, answer))
				first, failures, _ := sc.talk().ask("slow", 1)
				diverted := 0
				for range 8 {
					if out, _, _ := sc.talk().ask("hi", 1); out.pool != "A" {
						diverted++
					}
				}
				r.say("慢的那次%s", map[bool]string{true: "由备线接住", false: "失败"}[first.ok])
				r.say("之后被赶到备线 %d/8", diverted)
				r.want(failures == 0, "慢的那次应当切走")
				r.want(diverted == 0, "偶尔慢一次不应冷却主线")
			},
		},
		{
			name: "一直慢", pools: 2,
			what: "主线持续没声音，10 个新对话先后进来。",
			run: func(sc *scene, r *report) {
				sc.pools[0].set(silent)
				waited, failures := 0, 0
				for range 10 {
					_, f, took := sc.talk().ask("hi", 1)
					failures += f
					if took > 900*time.Millisecond {
						waited++
					}
				}
				r.say("白等首字超时的 %d/10", waited)
				r.say("失败 %d 次", failures)
				r.want(failures == 0, "应当全部由备线接住")
				if sc.cooldown > 0 {
					r.want(waited <= 2, "连续慢应当冷却主线")
				}
			},
		},
		{
			name: "全部挂掉再恢复", pools: 2,
			what: "两条线路同时报错 1.5 秒后恢复，用户每 0.2 秒试一次。",
			run: func(sc *scene, r *report) {
				for _, p := range sc.pools {
					p.set(status(502, "down"))
				}
				start := time.Now()
				for time.Since(start) < 1500*time.Millisecond {
					sc.talk().ask("hi", 1)
					time.Sleep(200 * time.Millisecond)
				}
				for _, p := range sc.pools {
					p.set(answer)
				}
				back, refused := time.Now(), 0
				for time.Since(back) < 10*time.Second {
					if out, _, _ := sc.talk().ask("hi", 1); out.ok {
						break
					}
					refused++
					time.Sleep(200 * time.Millisecond)
				}
				r.say("上游恢复后 %s 用户才恢复", sec(time.Since(back)))
				r.say("又被拒绝 %d 次", refused)
				r.want(refused == 0, "上游已恢复，不应再拒绝用户")
			},
		},
		{
			name: "主线恢复后回切", pools: 2,
			what: "主线报错一阵后恢复：新对话应回主线，已切走的对话留在备线保住缓存。",
			run: func(sc *scene, r *report) {
				a := sc.pools[0]
				a.set(status(503, "down"))
				old := sc.talk()
				old.ask("turn 1", 1)
				a.set(answer)
				time.Sleep((simCooldown + 1) * time.Second)
				fresh, _, _ := sc.talk().ask("hi", 1)
				stay, _, _ := old.ask("turn 2", 1)
				r.say("新对话走 %s", fresh.pool)
				r.say("老对话走 %s，缓存%s", stay.pool, map[bool]string{true: "命中", false: "丢失"}[stay.cached])
				r.want(fresh.pool == "A", "新对话没有回到主线")
				r.want(stay.pool == "B" && stay.cached, "老对话的缓存丢了")
			},
		},
		{
			name: "对话超长", pools: 2,
			what: "上游说上下文超长：应把原始错误码交给 Codex 去压缩，不换线路重试。",
			run: func(sc *scene, r *report) {
				sc.pools[0].set(contextTooLong)
				out, _, _ := sc.talk().ask("hi", 1)
				sc.pools[0].set(answer)
				next, _, _ := sc.talk().ask("hi", 1)
				r.say("用户收到 %s", out.errCode)
				r.say("备线被打 %d 次", hits(sc.pools[1]))
				r.say("下个用户走 %s", next.pool)
				r.want(out.errCode == "context_length_exceeded", "错误码丢了")
				r.want(next.pool == "A" && hits(sc.pools[1]) == 0, "不该牵连线路")
			},
		},
		{
			name: "说到一半断流", pools: 2,
			what: "主线出了字以后断开：不能把另一条线路的文字接上去，下一次重试应换线路。",
			run: func(sc *scene, r *report) {
				sc.pools[0].set(cutMidway)
				c := sc.talk()
				first, _, _ := c.ask("turn 1", 1)
				r.say("第一次收到%s", map[bool]string{true: "完整回复", false: "明确的失败"}[first.ok])
				r.want(!first.ok && first.errCode != "" && first.errCode != "cut", "断流没有给出明确的结束事件")
				second, _, _ := c.ask("turn 1", 1)
				r.say("重试走 %s", orNone(second.pool))
				if sc.cooldown > 0 {
					r.want(second.pool == "B" && second.ok, "重试没有换线路")
				}
			},
		},
		{
			name: "用户自己取消", pools: 2,
			what: "10 个用户在等首字时关掉窗口，不能算线路的错。",
			run: func(sc *scene, r *report) {
				a := sc.pools[0]
				a.set(silent)
				var wg sync.WaitGroup
				for range 10 {
					wg.Add(1)
					go func() {
						defer wg.Done()
						ctx, cancel := context.WithTimeout(bg, 300*time.Millisecond)
						defer cancel()
						sc.talk().send(ctx, "hi")
					}()
				}
				wg.Wait()
				a.set(answer)
				time.Sleep(300 * time.Millisecond)
				out, _, _ := sc.talk().ask("hi", 1)
				r.say("下个用户走 %s", out.pool)
				r.say("主线残留 %d 个请求", a.inflight.Load())
				r.want(out.pool == "A", "用户取消被当成了线路故障")
				r.want(a.inflight.Load() == 0, "取消后上游请求没有释放")
			},
		},
		{
			name: "11.5MB 大对话", pools: 2,
			what: "和事故里一样大的请求，主线只回空开头，备线要收到完整内容。",
			run: func(sc *scene, r *report) {
				a, b := sc.pools[0], sc.pools[1]
				a.set(stallAfterCreated)
				c := sc.talk()
				c.padding = strings.Repeat("x", 11_500_000)
				out, failures, took := c.ask("big", 2)
				r.say("用户等了 %s", sec(took))
				r.say("失败 %d 次", failures)
				r.want(out.ok && failures == 0, "大请求没有切走")
				r.want(b.lastSize.Load() == a.lastSize.Load() && b.lastSize.Load() > 11_500_000, "备线收到的内容不完整")
			},
		},
		{
			name: "主线时好时坏", pools: 2, load: true,
			what: "24 个用户各聊 8 轮，主线每 4 次有 1 次报错。",
			run: func(sc *scene, r *report) {
				sc.pools[0].set(every(4, status(502, "flaky"), answer))
				res := crowd(sc, 24, 8, 30*time.Millisecond, 6)
				r.say("用户看到 %d 次失败", res.failures)
				r.say("缓存命中 %.0f%%", res.cachePct())
				r.say("主线/备线 %d/%d", res.byPool["A"], res.byPool["B"])
				r.want(res.failures == 0, "用户不应看到失败")
			},
		},
		{
			name: "主线并发打满", pools: 2, load: true,
			what: "主线最多同时接 5 个、超过回 429；30 个用户一起聊。",
			run: func(sc *scene, r *report) {
				a := sc.pools[0]
				a.set(limited(5))
				res := crowd(sc, 30, 6, 30*time.Millisecond, 6)
				r.say("用户看到 %d 次失败", res.failures)
				r.say("主线/备线 %d/%d", res.byPool["A"], res.byPool["B"])
				r.say("缓存命中 %.0f%%", res.cachePct())
				r.want(res.failures == 0, "溢出的请求应由备线接住")
			},
		},
		{
			name: "上游关掉空闲连接", pools: 1,
			what: "一段对话聊 12 轮，每轮结束后上游都把空闲连接关掉；用户不应有感觉。",
			run: func(sc *scene, r *report) {
				c, failures := sc.talk(), 0
				for range 12 {
					out, _, _ := c.ask("hi", 1)
					if !out.ok {
						failures++
					}
					sc.pools[0].srv.CloseClientConnections()
				}
				r.say("失败 %d/12", failures)
				r.want(failures == 0, "把关掉的连接当成了上游故障")
			},
		},
		{
			name: "一个请求卡住", pools: 1, load: true,
			what: "一个请求在上游卡住时，另外 8 个用户同时聊天；不能被连累。",
			run: func(sc *scene, r *report) {
				a := sc.pools[0]
				sc.talk().ask("warm up", 1)
				a.set(once(1, silent, answer))
				go sc.talk().send(bg, "stuck")
				time.Sleep(200 * time.Millisecond)
				res := crowd(sc, 8, 5, 20*time.Millisecond, 1)
				r.say("其他人失败 %d 次", res.failures)
				r.say("首字 p95 %s", ms(percentile(res.first, .95)))
				r.want(res.failures == 0, "其他人被连累失败")
				r.want(percentile(res.first, .95) < 500*time.Millisecond, "其他人被拖慢")
			},
		},
		healthy(12, 10), healthy(60, 8), healthy(200, 5),
	}
}

// healthy 一切正常时的基线：新逻辑不能带来额外延迟、失败或缓存损失。
func healthy(users, turns int) *scenario {
	return &scenario{
		name: fmt.Sprintf("正常聊天 %d 人同时", users), pools: 2, load: true,
		what: fmt.Sprintf("线路都健康，%d 段对话各 %d 轮（线上近 14 天并发峰值是 12）。", users, turns),
		run: func(sc *scene, r *report) {
			res := crowd(sc, users, turns, 30*time.Millisecond, 6)
			r.say("失败 %d 次", res.failures)
			r.say("首字 p50 %s / p95 %s", ms(percentile(res.first, .5)), ms(percentile(res.first, .95)))
			r.say("缓存命中 %.0f%%", res.cachePct())
			r.say("到上游新建连接 %d 条", sc.pools[0].dials.Load())
			r.say("备线 %d 次", hits(sc.pools[1]))
			r.want(res.failures == 0, "不应有失败")
			r.want(hits(sc.pools[1]) == 0, "健康时不应切到备线")
			r.want(sc.pools[0].dials.Load() <= int64(2*users), "连接没有复用")
			r.want(res.cached == users*(turns-1), "缓存命中 %d，应为 %d", res.cached, users*(turns-1))
		},
	}
}

func orNone(s string) string {
	if s == "" {
		return "无（失败）"
	}
	return s
}
