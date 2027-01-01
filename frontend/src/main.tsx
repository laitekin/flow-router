import { StrictMode, Suspense, lazy } from 'react'
import { createRoot } from 'react-dom/client'
import {
  Link, Navigate, Route, RouterProvider, createBrowserRouter, createRoutesFromElements, useLocation,
} from 'react-router-dom'
import '@fontsource-variable/geist'
import '@fontsource-variable/geist-mono'
import { ThemeProvider } from '@/components/theme-provider'
import { AuthProvider } from '@/lib/auth-context'
import { RefreshProvider } from '@/lib/refresh-context'
import { AuthGate } from '@/components/auth/auth-gate'
import { LoadFailed, LoadingPanel } from '@/components/load-boundary'
import { resolveLegacyGatewayRedirect } from '@/lib/navigation'
import { Toaster } from '@/components/ui/sonner'
import '@/app/globals.css'

const AppShell = lazy(() => import('@/components/app-shell').then((m) => ({ default: m.AppShell })))
const DashboardPage = lazy(() => import('@/app/page'))
const ChannelsPage = lazy(() => import('@/app/channels-page'))
const ChannelRatesPage = lazy(() => import('@/app/channel-rates-page'))
const RechargePage = lazy(() => import('@/app/recharge-page'))
const ChannelDetailPage = lazy(() => import('@/app/channel-detail-page'))
const SettingsPage = lazy(() => import('@/app/settings-page'))
const GatewayPluginsPage = lazy(() => import('@/app/gateway-plugins-page'))
const Sub2APIPage = lazy(() => import('@/app/sub2api-page'))
const Sub2APIUsersPage = lazy(() => import('@/app/sub2api-users-page'))
const LineQualityPage = lazy(() => import('@/app/line-quality-page'))
const CacheWritesPage = lazy(() => import('@/app/cache-writes-page'))
const GatewayPage = lazy(() => import('@/components/gateway/gateway-page').then((m) => ({ default: m.GatewayPage })))
const SwitchboardPage = lazy(() => import('@/components/gateway/switchboard/switchboard-page').then((m) => ({ default: m.SwitchboardPage })))
const DispatchHealthPanel = lazy(() => import('@/components/monitor/dispatch-health-panel').then((m) => ({ default: m.DispatchHealthPanel })))
const BottomPanels = lazy(() => import('@/components/monitor/bottom-panels').then((m) => ({ default: m.BottomPanels })))

function LegacyGatewayRedirect() {
  return <Navigate to={resolveLegacyGatewayRedirect(useLocation().search)} replace />
}

function NotFound() {
  return (
    <div className="py-24 text-center">
      <h2 className="text-lg font-semibold">页面不存在</h2>
      <Link to="/" className="mt-3 inline-block text-sm text-brand hover:underline">回到仪表盘</Link>
    </div>
  )
}

// 用 data router 而不是 <BrowserRouter>：渠道配置页要靠 useBlocker 拦截未保存离开
const router = createBrowserRouter(
  createRoutesFromElements(
    <Route
      element={<Suspense fallback={<LoadingPanel fullPage />}><AppShell /></Suspense>}
      errorElement={<LoadFailed />}
    >
      <Route index element={<DashboardPage />} />
      <Route path="dispatch" element={<DispatchHealthPanel />} />
      <Route path="line-quality" element={<LineQualityPage />} />
      <Route path="channels" element={<ChannelsPage />} />
      <Route path="channels/rates" element={<ChannelRatesPage />} />
      <Route path="channels/:id" element={<ChannelDetailPage />} />
      <Route path="recharge" element={<RechargePage />} />
      <Route path="providers" element={<GatewayPage section="providers" />} />
      <Route path="gateway/switchboard" element={<SwitchboardPage />} />
      <Route path="gateway/groups" element={<GatewayPage section="groups" />} />
      <Route path="gateway/usage" element={<GatewayPage section="usage" />} />
      <Route path="gateway/prices" element={<GatewayPage section="prices" />} />
      <Route path="gateway/plugins" element={<GatewayPluginsPage />} />
      <Route path="sub2api" element={<Sub2APIPage />} />
      <Route path="sub2api/users" element={<Sub2APIUsersPage />} />
      <Route path="sub2api/cache-writes" element={<CacheWritesPage />} />
      <Route path="alerts" element={<BottomPanels full />} />
      <Route path="settings" element={<SettingsPage />} />
      {/* 旧地址 */}
      <Route path="gateway" element={<LegacyGatewayRedirect />} />
      <Route path="captcha" element={<Navigate to="/settings?tab=captcha" replace />} />
      <Route path="notifications" element={<Navigate to="/settings?tab=notifications" replace />} />
      <Route path="*" element={<NotFound />} />
    </Route>,
  ),
)

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <ThemeProvider attribute="class" defaultTheme="light" enableSystem disableTransitionOnChange>
      <AuthProvider>
        <AuthGate>
          <RefreshProvider>
            <RouterProvider router={router} />
          </RefreshProvider>
          {/* 让开顶栏，告警弹窗不挡上面的按钮 */}
          <Toaster richColors closeButton position="top-right" offset={{ top: 76 }} mobileOffset={{ top: 72 }} />
        </AuthGate>
      </AuthProvider>
    </ThemeProvider>
  </StrictMode>,
)
