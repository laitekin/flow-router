import { useEffect, useRef, useState } from "react"
import { useCalm } from "@/lib/use-media"

const DURATION = 400

/** 数字变了就滚过去，而不是跳过去。第一次直接显示。 */
export function Tween({ value, format }: { value: number; format: (n: number) => string }) {
  const calm = useCalm()
  const [shown, setShown] = useState(value)
  const at = useRef(value)
  useEffect(() => {
    const from = at.current
    if (from === value) return
    // 有一头是「没有数据」就不滚，中间的数没有意义
    if (calm || from <= 0 || value <= 0) {
      at.current = value
      setShown(value)
      return
    }
    const start = performance.now()
    let frame = requestAnimationFrame(function step(now) {
      const t = Math.min(1, (now - start) / DURATION)
      at.current = t === 1 ? value : from + (value - from) * (1 - (1 - t) ** 3)
      setShown(at.current)
      if (t < 1) frame = requestAnimationFrame(step)
    })
    return () => cancelAnimationFrame(frame)
  }, [value, calm])
  return <span className="tabular-nums">{format(shown)}</span>
}
