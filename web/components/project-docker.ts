import { request, savedTone, UNREAD, type EngineAnswer } from '../api.ts'
import { button, say, statusLine, whileBusy } from '../lib/dom.ts'
import { actions, field, form, showAnswer } from '../lib/form.ts'
import { checkbox } from '../lib/controls.ts'
import { pageHead } from '../lib/page.ts'
import { CHEAP_EVERY_MS, whileOpen, type WhileOpen } from '../lib/refresh.ts'
import { accessRiskOf, riskAcceptance, type ShownRisk } from './risk-notice.ts'
import { toast } from './toasts.ts'

interface DockerSetting {
  on: boolean
  risk: ShownRisk
}

function dockerOf(body: Record<string, unknown>, path: string): DockerSetting | null {
  const list: unknown[] = Array.isArray(body.projects) ? body.projects : []
  const found = list.find((p): p is Record<string, unknown> => p !== null && typeof p === 'object' && (p as Record<string, unknown>).path === path)
  return found && typeof found.docker === 'boolean' ? { on: found.docker, risk: accessRiskOf(found.dockerRisk) } : null
}

class SfProjectDocker extends HTMLElement {
  #path = ''
  #built = false
  #on = checkbox({ name: 'on' })
  #confirm = checkbox({ name: 'confirmed' })
  #acceptance = riskAcceptance(this.#confirm)
  #save = button('Save', 'primary small', undefined, 'submit', 'docker-save')
  #said = statusLine()
  #form: HTMLFormElement | null = null
  #poll: WhileOpen | null = null
  #setting: DockerSetting | null = null
  #failed = false
  #dirty = false
  #saving = false

  connectedCallback() {
    if (this.#built) {
      if (!this.#poll?.live) this.#watch()
      return
    }
    this.#built = true
    this.#on.dataset.key = 'docker-on'
    this.#confirm.dataset.key = 'docker-confirmed'
    this.#on.addEventListener('change', () => {
      this.#dirty = true
      this.#confirm.checked = false
      this.#asking()
    })
    this.#confirm.addEventListener('change', () => {
      this.#dirty = true
    })
    this.replaceChildren(
      ...pageHead({ title: 'Docker in sessions', level: 'h2', headingClass: 'label', intro: 'Whether each session of this project gets a Docker daemon of its own, which its agent controls.', docs: { doc: 'docker-in-sessions', key: 'docker-docs' } }),
      this.#form = form({
        children: [
          field('Docker in this project\'s sessions', this.#on, { kind: 'check', help: 'Off by default. A change takes effect at each session\'s next start or wake; running sessions keep what they started with.' }),
          ...this.#acceptance.nodes,
          actions([this.#save]),
        ],
        onSubmit: () => void this.#store(),
      }),
      this.#said,
    )
    this.#watch()
  }

  set path(value: string) {
    if (value === this.#path) return
    this.#path = value
    this.#dirty = false
    this.#setting = null
    this.#watch()
  }

  #watch() {
    this.#poll?.stop()
    this.#poll = null
    const path = this.#path
    if (!path || !this.isConnected || !this.#built) return
    this.#poll = whileOpen({
      root: this,
      everyMs: CHEAP_EVERY_MS,
      hold: () => (this.#dirty || this.#saving) && !!this.#setting,
      read: () => request('/api/projects'),
      same: a => JSON.stringify(a.ok ? dockerOf(a.body, path) : [a.status, a.message]),
      show: a => this.#took(a),
      near: () => ['docker-on'],
    })
  }

  #asking() {
    const s = this.#setting
    this.#acceptance.show(s && this.#on.checked && !s.on ? s.risk : null)
  }

  #took(a: EngineAnswer) {
    const s = a.ok ? dockerOf(a.body, this.#path) : null
    if (!s) {
      this.#failed = true
      say(this.#said, a.ok ? UNREAD : a.message, 'warn')
      return
    }
    if (this.#failed) say(this.#said, '')
    this.#failed = false
    this.#setting = s
    if (!this.#dirty) {
      this.#on.checked = s.on
      this.#confirm.checked = false
    }
    this.#asking()
  }

  async #store() {
    if (this.#save.getAttribute('aria-disabled') === 'true') return
    const asked = !this.#confirm.closest('[hidden]')
    const body = { path: this.#path, op: 'docker', on: this.#on.checked, ...(asked ? { confirmed: this.#confirm.checked } : {}) }
    say(this.#said, '')
    this.#saving = true
    const a = await whileBusy(this.#save, () => request('/api/project', body))
    this.#saving = false
    if (this.#form && !showAnswer(this.#form, a, this.#said, { tone: 'warn' })) return
    this.#failed = false
    this.#dirty = false
    toast({ id: `docker:${this.#path}`, title: a.message, tone: savedTone(a) })
    await this.#poll?.now()
  }
}

customElements.define('sf-project-docker', SfProjectDocker)

declare global {
  interface HTMLElementTagNameMap {
    'sf-project-docker': SfProjectDocker
  }
}
