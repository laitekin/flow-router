// 组级重试、故障转移与首字超时策略的 clamp / 生效判定。
package gateway

import (
	"errors"
	"strings"
	"time"
)

func (svc *Service) clampGroupRetryPolicy(retryCount, failoverMax, cooldownSec int) (int, int, int) {
	if retryCount < 0 {
		retryCount = 0
	}
	if retryCount > 10 {
		retryCount = 10
	}
	if failoverMax < 0 {
		failoverMax = 0
	}
	if failoverMax > 32 {
		failoverMax = 32
	}
	if cooldownSec < 0 {
		cooldownSec = 0
	}
	if cooldownSec > 86400 {
		cooldownSec = 86400
	}
	return retryCount, failoverMax, cooldownSec
}

// clampFirstTokenTimeoutSec 0=关闭；1～300 秒有效（小于 1 且非 0 时抬到 1）。
func (svc *Service) clampFirstTokenTimeoutSec(sec int) int {
	if sec <= 0 {
		return 0
	}
	if sec < 1 {
		return 1
	}
	if sec > 300 {
		return 300
	}
	return sec
}

// effectiveFirstTokenTimeout 决定本 attempt 实际使用的首字超时。
// 首字超时按渠道/路由独立计时，仅用于「失败后还能顺延到其它路由」时的快失败；
// 已是本请求最后一条可试路由时关闭（返回 0），让最后一枪老实等上游，避免无意义掐断。
func (svc *Service) effectiveFirstTokenTimeout(
	configured time.Duration,
	retryEnabled, failoverEnabled bool,
	failoversDone, failoverMax int,
	hasMoreRoutesAfterCurrent bool,
) time.Duration {
	if configured <= 0 {
		return 0
	}
	canFailoverToOther := retryEnabled && failoverEnabled &&
		failoversDone < failoverMax && hasMoreRoutesAfterCurrent
	if !canFailoverToOther {
		return 0
	}
	return configured
}

// 首字超时按请求体大小放宽的档位。Claude 对话约 4.3 字节/token：
// 200 KiB ≈ 50K、800 KiB ≈ 200K、2 MiB ≈ 500K token。
const (
	firstTokenBodyMedium = 200 << 10
	firstTokenBodyLarge  = 800 << 10
	firstTokenBodyHuge   = 2 << 20

	firstTokenReasoningExtra = 30 * time.Second
)

// scaleFirstTokenTimeout 在组配置基准上，按请求体大小与推理档位放宽首字超时。
//
// 超长上下文 / 高推理请求的正常首字本就慢，被固定阈值掐断后顺延到别的号池，
// 会丢掉 prompt cache 并按全量重写计费。小请求保持基准值，不拖慢故障切换；
// 推理加成也只给中等以上请求（Claude Code 几乎总是开着 thinking）。
//
// ceiling 是放宽后的上限；组配置本身更大时以组配置为准。结果始终小于 forwardTimeout。
func (svc *Service) scaleFirstTokenTimeout(
	configured time.Duration,
	bodyBytes int,
	reasoningEffort string,
	thinkingEnabled bool,
	ceiling, forwardTimeout time.Duration,
) time.Duration {
	if configured <= 0 {
		return 0
	}
	timeout := configured
	switch {
	case bodyBytes >= firstTokenBodyHuge:
		timeout += 120 * time.Second
	case bodyBytes >= firstTokenBodyLarge:
		timeout += 60 * time.Second
	case bodyBytes >= firstTokenBodyMedium:
		timeout += 30 * time.Second
	}
	if bodyBytes >= firstTokenBodyMedium && (thinkingEnabled || isHighReasoningEffort(reasoningEffort)) {
		timeout += firstTokenReasoningExtra
	}
	timeout = min(timeout, max(configured, ceiling))
	if forwardTimeout > time.Second && timeout >= forwardTimeout {
		timeout = forwardTimeout - time.Second
	}
	return timeout
}

func isHighReasoningEffort(effort string) bool {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "high", "xhigh", "max":
		return true
	}
	return false
}

// errFirstTokenTimeout 首字超时，按传输类错误走重试/顺延。
var errFirstTokenTimeout = errors.New("first token timeout")

func (svc *Service) isFirstTokenTimeout(err error) bool {
	return err != nil && (errors.Is(err, errFirstTokenTimeout) || strings.Contains(err.Error(), "first token timeout"))
}
