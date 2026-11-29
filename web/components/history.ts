import { el, ensureId, visible } from '../lib/dom.ts'
import type { HistoryLine } from '../types.ts'
import { when } from './push-panel.ts'

export interface HistoryView {
  lines: HistoryLine[]
  tips: string[]
  label: string
  heading?: string
}

class SfHistory extends HTMLElement {
  #key = ''

  connectedCallback() {
    if (!this.#key) this.hidden = true
  }

  set view(v: HistoryView | null) {
    const key = JSON.stringify(v && (v.lines.length || v.tips.length) ? [v.heading, v.label, v.tips, v.lines.map(l => [l.time, when(l.time), l.tone, l.text])] : null)
    if (key === this.#key) return
    this.#key = key
    this.hidden = !v || (!v.lines.length && !v.tips.length)
    if (!v || this.hidden) {
      this.replaceChildren()
      return
    }
    const heading = v.heading ? el('h2', 'label', v.heading) : null
    const parts: Node[] = heading ? [heading] : []
    if (v.lines.length) {
      const label = heading ?? el('p', 'history-label', v.label)
      const list = el('ol', 'history')
      list.setAttribute('aria-labelledby', ensureId(label))
      list.append(...v.lines.map(line))
      parts.push(...(heading ? [el('p', 'history-note', v.label)] : [label]), list)
    }
    parts.push(...v.tips.map(t => el('p', 'history-tip', visible(t))))
    this.replaceChildren(...parts)
  }
}

function line(e: HistoryLine): HTMLLIElement {
  const li = el('li', e.tone)
  const at = el('time', 'history-time', e.time ? when(e.time) : '')
  if (e.time) at.dateTime = new Date(e.time).toISOString()
  li.append(at, visible(e.text))
  return li
}

customElements.define('sf-history', SfHistory)

declare global {
  interface HTMLElementTagNameMap {
    'sf-history': SfHistory
  }
}
