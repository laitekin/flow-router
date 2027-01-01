// 只读数据的短期记忆：再次进入一个页面时先显示上次的内容，同时在后台取新的。
//
// 只有明确说可以记的接口才进来，会带出表单的配置类接口不行，免得把旧设置存回去。
// 任何修改操作、登录和退出都会清空，见 api.ts。

const MAX = 80

const store = new Map<string, unknown>()

export function recall<T>(path: string): T | undefined {
  return store.get(path) as T | undefined
}

export function remember(path: string, data: unknown) {
  store.delete(path)
  store.set(path, data)
  // 网址里带时间范围的会越攒越多，最久没更新的先丢
  if (store.size > MAX) store.delete(store.keys().next().value!)
}

export function forgetAll() {
  store.clear()
}

/** 同一个接口换参数（筛选、翻页、时间范围），旧内容可以先留着；换成另一个对象就不行。 */
export function sameResource(a: string, b: string): boolean {
  return a.split("?")[0] === b.split("?")[0]
}
