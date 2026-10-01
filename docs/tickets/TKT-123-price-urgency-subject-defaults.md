# Ticket: Price text, urgency normalization, and subject required field

- **Type:** feature
- **Tags:** frontend
- **Status:** open
- **Responsible agent:** frontend-dev
- **Created:** 2026-09-19
- **Linked sessions:** `docs/sessions/2026-09-18.md`

## Goal

Fix three field behaviors in the TS parser:
1. `price` is a text string containing currency + priceAmount (e.g., `"$20 USD"`, `"5 USD"`)
2. `urgency` uses normalized values `low|medium|high`
3. `subject` is always populated (required field) — defaults to `"general"` when unspecified

## Background / context

Per `reference-phrases.json`:
```json
"price": {
  "decimal": "the detected price. defaults to 5 USD"
}
```

The `price` field should be a human-readable text combining currency and amount, not a tier label.

## Changes

### 1. Price as text (currency + amount)
File: `hf-intent-parser.ts`

```ts
const CURRENCY_SYMBOLS: Record<string, string> = {
  USD: '$',
  EUR: '€',
  GBP: '£',
  JPY: '¥',
  PHP: '₱',
  CAD: 'C$',
  MXN: 'MX$',
  KRW: '₩',
  INR: '₹',
  BRL: 'R$',
  AUD: 'A$',
  HKD: 'HK$',
  SGD: 'S$',
  THB: '฿',
  VND: '₫',
  CNY: '¥',
  TWD: 'NT$',
  MYR: 'RM',
  IDR: 'Rp',
  SEK: 'kr',
  NOK: 'kr',
  DKK: 'kr',
  CHF: 'CHF',
  PLN: 'zł',
  CZK: 'Kč',
  HUF: 'Ft',
  RON: 'lei',
  TRY: '₺',
  ILS: '₪',
  AED: 'د.إ',
  SAR: '﷼',
  NZD: 'NZ$',
  ZAR: 'R',
};

const priceAmount = priceAmountExplicit ?? HF_INTENT_PARSER_DEFAULT_PRICE_AMOUNT;
const priceCurrency = currencyExplicit ?? 'USD';
const symbol = CURRENCY_SYMBOLS[priceCurrency] ?? priceCurrency;
const priceText = `${symbol}${priceAmount} ${priceCurrency}`;
const price: HfFieldScore = {
  value: priceText,
  confidence: priceAmountExplicit === undefined ? PARSER_DEFAULTS_CONFIDENCE : 1,
};
```

Default currency is always `USD` — never inferred from browser region/locale. Only explicit markers (`€`, `EUR`, `£`, `GBP`, etc.) override it.

### 2. Urgency normalization
Replace `URGENCY_RULES` values:
```ts
const URGENCY_RULES: DeterministicRule[] = [
  { value: 'high', markers: ['urgent', 'asap', 'immediately', 'emergency'] },
  { value: 'medium', markers: ['soon', 'quickly', 'today', 'tomorrow'] },
  { value: 'low', markers: ['flexible', 'whenever', 'weekend'] },
];
```

### 3. Subject required field
```ts
const subjectValue = subject.value ?? 'general';
const subject: HfFieldScore = {
  value: subjectValue,
  confidence: subject.value === undefined ? PARSER_DEFAULTS_CONFIDENCE : subject.confidence,
};
```

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-09-19 | `price` is a text string combining currency + priceAmount | Per `reference-phrases.json` `price.decimal` schema, price should be human-readable text, not a tier label. | Keep tier labels cheapest/budget/premium (rejected: schema specifies decimal price, not tier) |
| 2026-09-19 | `urgency` normalized to `low\|medium\|high` | Existing values `urgent\|soon\|flexible` are not comparable/categorical. `low\|medium\|high` is a standard ordered scale. | Keep existing values (rejected: not semantically ordered) |
| 2026-09-19 | `subject` defaults to `"general"` | Subject is a required field — downstream consumers expect it populated. "general" is the safe fallback. | Leave undefined (rejected: required field, nulls break downstream) |
| 2026-09-19 | Default currency always `USD`, only explicit mention overrides | User specified "default is always in USD". Browser region/locale should not infer currency. | Infer from browser region (rejected: user rejected this approach) |
| 2026-09-19 | Currency symbol mapping per currency code | Hardcoding `$` is wrong for EUR/GBP/JPY/etc. Use a symbol lookup table. | Always use ISO code only (rejected: user wants proper symbol) |

## Acceptance criteria

- [ ] `price` outputs text like `"€20 EUR"` or `"$5 USD"` (default USD with correct symbol)
- [ ] `urgency` uses `low|medium|high`
- [ ] `subject` defaults to `"general"` when unspecified
- [ ] All tests pass

## Verification

<bun test src/lib/auth/search-pipeline/hf-intent-parser.spec.ts —all tests pass.>
