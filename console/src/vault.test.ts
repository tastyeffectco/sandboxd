import { describe, expect, it } from 'vitest'
import { ASSISTANT_TAG, NAME_RE, SANDBOXD_AGENT_ID, tidyName } from './vault'

describe('vault names', () => {
  it('tidies what people type into a setting name', () => {
    expect(tidyName('openai api key')).toBe('OPENAI_API_KEY')
    expect(tidyName('stripe-secret')).toBe('STRIPE_SECRET')
    expect(tidyName('  Telegram  bot - token ')).toBe('_TELEGRAM_BOT_TOKEN_')
    expect(tidyName('DB_PASSWORD')).toBe('DB_PASSWORD')
  })

  it('accepts tidy names and refuses punctuation, so the friendly hint shows', () => {
    for (const ok of ['OPENAI_API_KEY', 'DB_PASSWORD', 'KEY2', '_PRIVATE']) expect(NAME_RE.test(ok), ok).toBe(true)
    for (const bad of ['', 'my.key', 'openai_api_key', 'KEY WITH SPACE', 'KEY-DASH', 'ÉTÉ'])
      expect(NAME_RE.test(bad), bad).toBe(false)
    // Dots and other punctuation survive tidying and are then refused with the hint.
    expect(NAME_RE.test(tidyName('my.key'))).toBe(false)
  })

  it('names the sandboxd agent the way the engine does', () => {
    expect(SANDBOXD_AGENT_ID).toBe('sandboxd-assistant')
    expect(ASSISTANT_TAG).toBe('sandboxd:assistant')
  })
})
