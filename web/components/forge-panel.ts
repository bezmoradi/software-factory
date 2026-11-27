import { busy, button, el, emit, focusedKey, labelError, refocus, say, shown, statusLine, unspoofed, visibleCommand } from '../lib/dom.ts'
import { actions, field, form, showAnswer } from '../lib/form.ts'
import { codeBlock } from './code-block.ts'
import { saidOf } from '../lib/json.ts'
import type { EngineAnswer, ForgePanelView, SessionForge } from '../types.ts'
import { checkbox } from '../lib/controls.ts'
import { tooltip } from '../lib/tooltip.ts'

type ForgeAnswer = HTMLElementEventMap['sf-forge-answer']['detail']

function secretKey(f: SessionForge): string {
  return JSON.stringify([f.card, f.secretAt ?? '', f.secretLine ?? ''])
}

function clock(ms: number): string {
  return ms ? new Date(ms).toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' }) : ''
}

function safeLink(url: string): string {
  try {
    const u = new URL(url)
    return u.protocol === 'https:' && !u.username && !u.password ? u.href : ''
  } catch {
    return ''
  }
}

class SfForgePanel extends HTMLElement {
  #key = ''
  #drafts = new Map<string, boolean>()
  #confirmed = new Set<string>()
  #refused = new Map<string, string>()
  #said = new Map<string, string>()
  #answered = ''
  #value: ForgePanelView | null = null

  connectedCallback() {
    if (!this.#key) this.hidden = true
  }

  set view(value: ForgePanelView | null) {
    const key = JSON.stringify(value)
    if (key === this.#key) return
    this.#key = key
    this.#value = value
    const list = value?.forge ?? []
    for (const card of [...this.#said.keys()]) if (!list.some(f => f.card === card)) this.#said.delete(card)
    this.hidden = !list.length
    if (!value || !list.length) {
      this.replaceChildren()
      return
    }
    const focused = focusedKey(this)
    for (const card of [...this.#drafts.keys()]) if (!list.some(f => f.card === card && f.state === 'waiting')) this.#drafts.delete(card)
    const flagged = new Set(list.filter(f => f.state === 'waiting' && f.secretAt).map(secretKey))
    for (const key of [...this.#confirmed]) if (!flagged.has(key)) this.#confirmed.delete(key)
    for (const key of [...this.#refused.keys()]) if (!flagged.has(key)) this.#refused.delete(key)
    const parts: Node[] = [el('h2', 'label', 'Issues and pull requests')]
    for (const f of [...list].reverse()) parts.push(this.#card(f, value))
    this.replaceChildren(...parts)
    for (const f of list) {
      const refused = f.state === 'waiting' ? this.#refused.get(secretKey(f)) : undefined
      const check = refused ? this.querySelector<HTMLInputElement>(`input[data-key="${CSS.escape(`secret:${f.card}`)}"]`) : null
      if (check && refused) labelError(check, refused)
    }
    refocus(this, focused)
  }

  #comment(f: SessionForge, value: ForgePanelView): HTMLElement {
    const box = el('div', 'forge-card')
    const { label: word, tone } = saidOf(f.said, f.state)
    const head = el('div', 'row forge-head')
    head.append(el('span', `tag ${tone}`, word), el('span', 'small', `Comment on pull request #${f.number} in ${shown(f.repo)}`), el('span', 'small muted forge-time', clock(f.at || f.asked)))
    box.append(head)
    if (f.note) box.append(el('p', 'small muted', f.note))
    if (f.body) box.append(this.#body(unspoofed(f.body), `The comment on pull request #${f.number}`))
    if (f.state === 'waiting') box.append(...this.#waiting(f, value, 'Post comment', () => ({ card: f.card, approve: true })))
    if (f.url && f.state === 'commented') {
      const line = el('p', 'small forge-link')
      const href = safeLink(f.url)
      if (href) {
        const a = el('a', '', 'The comment on GitHub')
        a.href = href
        a.target = '_blank'
        a.rel = 'noopener noreferrer'
        line.append(a)
      } else line.append(shown(f.url))
      box.append(line)
    }
    if (f.reason && f.state === 'failed') box.append(el('p', 'small bad', shown(f.reason)))
    if (f.state !== 'waiting') box.append(...this.#saidLine(f))
    return box
  }

  #saidLine(f: SessionForge): HTMLElement[] {
    const said = this.#said.get(f.card)
    if (!said) return []
    const line = statusLine('small')
    say(line, said, 'bad')
    return [line]
  }

  #card(f: SessionForge, value: ForgePanelView): HTMLElement {
    if (f.kind === 'comment') return this.#comment(f, value)
    const box = el('div', 'forge-card')
    const pull = f.kind === 'pull-request'
    const { label: word, tone } = saidOf(f.said, f.state)
    const head = el('div', 'row forge-head')
    head.append(el('span', `tag ${tone}`, word))
    if (pull && f.draft && (f.state === 'opened' || f.state === 'sending')) head.append(el('span', 'tag', 'draft'))
    head.append(el('span', 'small', `${f.kindLabel ?? ''} in ${shown(f.repo)}`), el('span', 'small muted forge-time', clock(f.at || f.asked)))
    box.append(head, el('p', 'forge-title', shown(f.title)))
    if (pull) box.append(el('p', 'small muted forge-refs', `From ${shown(f.head)} into ${shown(f.base)}`))
    if (f.state === 'waiting' || f.state === 'sending') {
      if (f.note) box.append(el('p', 'small muted', f.note))
      box.append(this.#body(f.body ? unspoofed(f.body) : '(no body)', `Body of the ${pull ? 'pull request' : 'issue'}`))
    }
    if (f.number && f.url) {
      const line = el('p', 'small forge-link')
      const href = safeLink(f.url)
      const label = `${pull ? 'Pull request' : 'Issue'} #${f.number}`
      if (href) {
        const a = el('a', '', label)
        a.href = href
        a.target = '_blank'
        a.rel = 'noopener noreferrer'
        line.append(a)
      } else line.append(label)
      box.append(line)
    }
    if (f.reason && f.state === 'waiting' && pull) box.append(el('p', 'small bad', `Asking again: ${shown(f.reason)}.`))
    if (f.reason && (f.state === 'failed' || f.state === 'denied' || f.state === 'opened' || f.state === 'unclear')) box.append(el('p', `small ${f.state === 'failed' ? 'bad' : 'muted'}`, shown(f.reason)))
    if (pull && f.draft && f.state === 'opened') box.append(el('p', 'small muted', 'It opened as a draft: mark it ready for review under Pull request, or on GitHub, when you want reviews.'))
    if (f.state === 'unclear') box.append(this.#matches(f))
    if (f.state === 'waiting') {
      box.append(...this.#waiting(f, value, pull ? (f.reason ? 'Open pull request at the new commit' : 'Open pull request') : 'Open issue', () => pull ? { card: f.card, approve: true, draft: this.#drafts.get(f.card) ?? true } : { card: f.card, approve: true }, pull, `The engine opens it on ${shown(f.host)} with your saved token`))
    } else box.append(...this.#saidLine(f))
    return box
  }

  #body(text: string, name: string): HTMLElement {
    return codeBlock({ text: visibleCommand(text), label: name, wrap: true })
  }

  #waiting(f: SessionForge, value: ForgePanelView, text: string, answer: () => ForgeAnswer, draft = false, title = ''): Node[] {
    const off = value.answering || !!value.disabled
    const key = secretKey(f)
    const children: Node[] = []
    let check: HTMLInputElement | null = null
    const approve = button(text, 'primary small', undefined, 'submit', `approve:${f.card}`)
    approve.setAttribute('aria-disabled', String(off))
    const line = statusLine('small')
    const said = this.#said.get(f.card)
    if (said) say(line, said, 'bad')
    const deny = button('Deny', 'small', () => {
      if (off) return
      this.#answered = deny.dataset.key ?? ''
      this.#said.delete(f.card)
      emit(this, 'sf-forge-answer', { card: f.card, approve: false, refused: a => this.#refuse(f.card, key, a) })
    }, 'button', `deny:${f.card}`)
    deny.setAttribute('aria-disabled', String(off))
    if (f.secretAt) {
      const box = el('div', 'forge-secret')
      box.append(el('p', 'small bad', `This looks like a secret: ${shown(f.secretAt)}.`))
      if (f.secretLine) {
        box.append(codeBlock({ text: shown(f.secretLine), label: `The line that looks like a secret, ${shown(f.secretAt)}`, wrap: true }))
      }
      const input = checkbox({ name: 'confirmed', checked: this.#confirmed.has(key) })
      input.disabled = off
      input.dataset.key = `secret:${f.card}`
      input.addEventListener('change', () => {
        this.#refused.delete(key)
        if (input.checked) this.#confirmed.add(key)
        else this.#confirmed.delete(key)
      })
      box.append(field('I checked it: this isn\'t a secret, and it can go to the git host', input, { kind: 'check' }))
      check = input
      children.push(box)
    }
    children.push(actions([deny, ...(title ? tooltip(approve, title) : [approve])], draft ? [this.#draftBox(f, off)] : []), line)
    const place = form({ cls: 'forge-form', children, onSubmit: () => {
      if (off) return
      this.#answered = approve.dataset.key ?? ''
      this.#said.delete(f.card)
      emit(this, 'sf-forge-answer', { ...answer(), ...(check ? { confirmed: check.checked } : {}), refused: a => this.#refuse(f.card, key, a) })
    } })
    place.dataset.card = f.card
    const parts: Node[] = [place]
    if (value.answering && this.#answered === approve.dataset.key) busy(approve, true)
    if (value.answering && this.#answered === deny.dataset.key) busy(deny, true)
    if (value.disabled) parts.push(el('p', 'small muted', shown(value.disabled)))
    return parts
  }

  #refuse(card: string, key: string, a: EngineAnswer): boolean {
    if (a.ok || !this.#value?.forge.some(f => f.card === card)) return false
    if (a.field === 'confirmed') this.#refused.set(key, a.message)
    else this.#said.set(card, a.message)
    const place = this.querySelector<HTMLFormElement>(`form[data-card="${CSS.escape(card)}"]`)
    if (place) showAnswer(place, a, place.querySelector<HTMLElement>(':scope > [role="status"]'))
    else {
      this.#key = ''
      this.view = this.#value
    }
    return true
  }

  #draftBox(f: SessionForge, off: boolean): HTMLDivElement {
    const box = checkbox({ checked: this.#drafts.get(f.card) ?? true })
    box.disabled = off
    box.dataset.key = `draft:${f.card}`
    box.addEventListener('change', () => this.#drafts.set(f.card, box.checked))
    const draft = field('Open as a draft', box, { kind: 'check' })
    draft.append(tooltip(box, 'A draft pull request starts no review requests; you mark it ready on GitHub. If GitHub doesn\'t offer drafts for this repository, it opens ready for review.')[1]!)
    return draft
  }

  #matches(f: SessionForge): HTMLElement {
    const list = f.matches ?? []
    if (!list.length) return el('p', 'small muted', 'Check the repository on the git host before you or the agent ask for it again.')
    const box = el('div', 'forge-matches')
    box.append(el('p', 'small', 'Opened since you approved it. Check these before anyone asks for it again:'))
    const ul = el('ul', 'small forge-match-list')
    for (const m of list) {
      const li = el('li', '')
      const href = safeLink(m.url)
      const label = `#${m.number} ${shown(m.title)}`
      if (href) {
        const a = el('a', '', label)
        a.href = href
        a.target = '_blank'
        a.rel = 'noopener noreferrer'
        li.append(a)
      } else li.append(label)
      li.append(el('span', 'muted', ` ${clock(m.created)}${m.exact ? ', same title and text' : ''}`))
      ul.append(li)
    }
    box.append(ul)
    return box
  }
}

customElements.define('sf-forge-panel', SfForgePanel)

declare global {
  interface HTMLElementTagNameMap {
    'sf-forge-panel': SfForgePanel
  }
}
