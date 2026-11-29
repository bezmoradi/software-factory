import { el, labelError, visible } from '../lib/dom.ts'
import { field } from '../lib/form.ts'
import type { AccessRisk } from '../types.ts'

export type ShownRisk = Pick<AccessRisk, 'level' | 'label' | 'says' | 'accept'>

const LOOK = ['notice', 'small', 'access-risk']

const text = (v: unknown): string => (typeof v === 'string' ? v : '')
const record = (v: unknown): Record<string, unknown> => (v !== null && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {})
const strings = (v: unknown): string[] => (Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : [])

export function accessRiskOf(v: unknown): AccessRisk {
  const r = record(v)
  return { scope: text(r.scope), expires: text(r.expires), level: text(r.level), label: text(r.label), says: strings(r.says), accept: text(r.accept), off: text(r.off) }
}

class SfRiskNotice extends HTMLElement {
  #risk: ShownRisk | null = null

  connectedCallback() {
    this.classList.add(...LOOK)
  }

  get risk(): ShownRisk | null {
    return this.#risk
  }

  set risk(value: ShownRisk | null) {
    this.#risk = value
    this.classList.add(...LOOK)
    if (!value) {
      delete this.dataset.level
      this.replaceChildren()
      return
    }
    this.dataset.level = value.level
    const label = el('p')
    label.append(el('strong', '', visible(value.label)))
    const says = el('ul', 'access-says')
    for (const line of value.says) says.append(el('li', '', visible(line)))
    this.replaceChildren(label, says)
  }
}

customElements.define('sf-risk-notice', SfRiskNotice)

export interface RiskAcceptance {
  readonly nodes: HTMLElement[]
  show(risk: ShownRisk | null): void
}

let notices = 0

export function riskAcceptance(confirm: HTMLInputElement): RiskAcceptance {
  const notice = el('sf-risk-notice')
  notice.id = `risk-notice-${++notices}`
  notice.hidden = true
  const words = document.createTextNode('')
  const box = field(words, confirm, { kind: 'check' })
  box.hidden = true
  const described = (confirm.getAttribute('aria-describedby') ?? '').split(' ').filter(Boolean)
  confirm.setAttribute('aria-describedby', [...described, notice.id].join(' '))
  let shown = ''
  return {
    nodes: [notice, box],
    show(risk) {
      const key = JSON.stringify(risk && [risk.level, risk.label, risk.says, risk.accept ?? ''])
      if (key !== shown) labelError(confirm, '')
      shown = key
      notice.risk = risk
      notice.hidden = !risk
      words.data = visible(risk?.accept ?? '')
      box.hidden = !risk?.accept
    },
  }
}

declare global {
  interface HTMLElementTagNameMap {
    'sf-risk-notice': SfRiskNotice
  }
}
