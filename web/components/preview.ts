import { UNREAD, type EngineAnswer } from '../api.ts'
import { busy, button, el, say, statusLine } from '../lib/dom.ts'
import { modal } from '../lib/dialog.ts'
import { dropdown, option } from '../lib/controls.ts'
import { actions, field, form } from '../lib/form.ts'

type Post = (path: string, body: unknown) => Promise<EngineAnswer>

const ROUTE = '/api/preview'

interface Ports {
  port: number
  ports: number[]
}

function portsOf(a: EngineAnswer): Ports | null {
  const got = a.body
  if (!a.ok || typeof got.port !== 'number' || !Array.isArray(got.ports)) return null
  return { port: got.port, ports: got.ports.filter((p): p is number => typeof p === 'number') }
}

function tabOf(a: EngineAnswer): string | null {
  return portsOf(a) && typeof a.body.tab === 'string' ? a.body.tab : null
}

export function openPreview(post: Post, sid: string): void {
  const line = statusLine()
  const pick = dropdown({ name: 'port' })
  const open = button('Open in a new tab', 'primary small', undefined, 'submit')
  const picker = form({ inline: true, onSubmit: () => launch(), children: [field('Port', pick, { kind: 'inline' }), actions([open])] })
  picker.hidden = true
  let closed = false
  const fill = (o: Ports) => {
    pick.replaceChildren(...o.ports.map(p => option(String(p), String(p), { selected: p === o.port })))
    picker.hidden = false
  }
  const launch = () => {
    if (open.getAttribute('aria-disabled') === 'true') return
    const tab = window.open('', '_blank')
    if (!tab) {
      say(line, 'The browser blocked the new tab. Allow pop-ups for this page, then press Open in a new tab again.', 'bad')
      return
    }
    tab.opener = null
    busy(open, true)
    say(line, 'Opening the preview…')
    void post(ROUTE, { op: 'open', sid, port: Number(pick.value) }).then(a => {
      busy(open, false)
      const o = portsOf(a)
      const url = tabOf(a)
      if (!o || !url) {
        tab.close()
        if (!closed) say(line, a.ok ? UNREAD : a.message, 'bad')
        return
      }
      tab.location.replace(url)
      if (closed) return
      fill(o)
      say(line, `Port ${o.port} is open in a new tab.`)
    })
  }
  const m = modal({
    kind: 'preview',
    title: 'Preview',
    docs: 'preview',
    body: [
      el('p', 'small', 'The app this session runs, written by the agent, in a tab of its own. It updates as the agent saves.'),
      picker, line,
    ],
    actions: [button('Close', 'ghost small', () => m.close())],
  })
  m.onClose(() => {
    closed = true
  })
  say(line, 'Reading the session’s ports…')
  void post(ROUTE, { op: 'read', sid }).then(a => {
    if (closed) return
    const o = portsOf(a)
    if (!o) {
      say(line, a.ok ? UNREAD : a.message, 'bad')
      return
    }
    fill(o)
    say(line, '')
  })
}
