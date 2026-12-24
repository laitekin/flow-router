import { useEffect, useRef } from "react"
import QRCode from "qrcode"

/** 易支付类上游返回的是一张表单，需要用 POST 打开支付页。 */
export function openFormInNewTab(action: string, fields: Record<string, string>) {
  const form = document.createElement("form")
  form.method = "POST"
  form.action = action
  form.target = "_blank"
  form.style.display = "none"
  Object.entries(fields).forEach(([key, value]) => {
    const input = document.createElement("input")
    input.type = "hidden"
    input.name = key
    input.value = value
    form.appendChild(input)
  })
  document.body.appendChild(form)
  form.submit()
  document.body.removeChild(form)
}

/** 付款二维码。始终白底，深色模式下也要能扫。 */
export function PaymentQR({ code, size = 220 }: { code: string; size?: number }) {
  const ref = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    if (ref.current && code) void QRCode.toCanvas(ref.current, code, { width: size, margin: 1 })
  }, [code, size])
  return <canvas ref={ref} width={size} height={size} className="rounded-lg bg-white p-2" role="img" aria-label="付款二维码" />
}
