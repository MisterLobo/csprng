//! Deterministic intent envelope (TKT-106a deterministic-default slice, 2026-09-18).
//!
//! Pure-Rust port of the TS deterministic extractors — the rule/regex tables
//! from `apps/web/src/lib/auth/search-pipeline/hf-intent-parser.ts` plus the
//! lexical service/subject fallback from `client-pipeline.ts`
//! (`lexicalFallbackIntent`). Core-only string ops, zero new deps, offline,
//! no weights, no network.
//!
//! # Flat/composable constraint (user, 2026-09-18)
//!
//! The pipeline MUST stay flat — no nested if/else branching for language
//! detection or safety checks. Each extractor below is an independent
//! single-pass table scan over the same filtered-text haystack: substring
//! tables (`extract_by_substr_rules`), word-boundary tables
//! (`earliest_word_table`), and the clock/region/offset/amount scanners.
//! Language is one `(es, fr)` tuple match (no per-language branches); the
//! safety screen lives in [`crate::parser`] and runs before this module is
//! ever called. Composing a new field means adding a table + one line in
//! [`parse_deterministic`] — never a branch.
//!
//! # TS source map (verified 2026-09-18 against `hf-intent-parser.ts`)
//!
//! * `TIME_MARKER_RULES` + `TIME_HOUR_RANGES` + `CLOCK_REGEX` →
//!   [`extract_time`] (clock hour wins, so `6PM` → evening; word boundaries
//!   so `exams` never trips bare `am`; `late evening` beats bare `late` via
//!   longer-wins ties; evening-before-afternoon table order kept).
//! * `LANGUAGE_RULES` → [`extract_language`] (`en` default, `es`/`fr`,
//!   `mixed` on co-occurrence).
//! * `AUDIENCE_RULES` / `URGENCY_RULES` → [`extract_audience`] /
//!   [`extract_urgency`] (first-marker-wins table order, substring).
//! * `TIMEZONE_ABBREVIATIONS` + `REGION_CITY_REGEX` + `UTC_OFFSET_REGEX` →
//!   [`extract_timezone`] (earliest wins; abbreviations return canonical
//!   upper form; `Region/City` verbatim; offsets uppercased spaceless).
//!   `CET` is detected although absent from `reference-phrases.json` (seed,
//!   not closed set — same reasoning as TS).
//! * `WEEKDAY_RULES` + `RELATIVE_DAY_RULES` + clock → [`extract_datetime`]
//!   (`Friday 18:00`, `today 16:00`, time-only `18:00`, day-only `tomorrow`;
//!   full calendar resolution stays server-side, as in TS).
//! * `CURRENCY_RULES` → [`extract_currency_code`] (explicit code or `None`;
//!   the `USD` default is applied by [`parse_deterministic`], mirroring the
//!   TS caller).
//! * `COUNTRY_RULES` → [`extract_country`] (`US`/`CA`/`MX`; 2-letter codes
//!   match case-sensitive uppercase so pronoun `us` never maps to `US`).
//! * `PRICE_AMOUNT_REGEX` → [`extract_price_amount`] (currency marker
//!   required, so clocks like `6PM` never fabricate prices).
//! * `lexicalFallbackIntent` → service/subject in [`parse_deterministic`]
//!   (`tutor` → `tutoring` else `unknown`; `math` → `math` else `general`).
//! * Feature-hash vector + L2 norm + `EMBEDDING_DIM = 384` stay in
//!   [`crate::parser`] ([`crate::parser::EMBEDDING_DIM`]) — this module builds
//!   the envelope; the parser hashes its canonical JSON exactly as before.
//!
//! # MiniLM-similarity honesty (read before claiming parity)
//!
//! `service_type`/`subject`/`price`-tier **cosine similarity** is TS-only:
//! MiniLM needs an ONNX runtime unavailable to Rust wasm (ort/fastembed are
//! native-only by vendor design), so this module is lexical/similarity-free
//! for those three fields. Consequences:
//!
//! * `price` is always `None` here (the JSON `cheapest`/`budget`/`premium`
//!   tiers are similarity-scored in TS; no deterministic keyword fallback is
//!   invented — inventing one would silently diverge from the measured path).
//! * `price_amount` defaults to [`DEFAULT_PRICE_AMOUNT`] (`Some(5.0)` USD)
//!   when no explicit currency-marked number is present (user direction
//!   2026-09-18, provenance `reference-phrases.json` `price.decimal`:
//!   "the detected price. defaults to 5 USD"). Confidence semantics: this is
//!   a schema default, NOT a measurement — deterministic tables have no
//!   numeric confidence, so `Some(5.0)` means "absent, defaulted" and explicit
//!   amounts override it. Pairs with the `USD` currency default.
//! * `service_type`/`subject` use the narrow lexical fallback (`tutor`,
//!   `math`), NOT full-vocabulary keyword tables — same values TS falls back
//!   to when similarity is unavailable.
//! * Hash vectors remain deterministic + shape-compatible (384-dim,
//!   L2-normalized) but NOT MiniLM-semantic: the TS `0.65` threshold and the
//!   TKT-106i benchmark must be recalibrated, never reused.
//!
//! # Intentional divergences from TS (each with reasoning)
//!
//! 1. **Word-boundary tutor/math** (vs TS whitespace-split tokens): TS splits
//!    on `/\s+/`, so trailing punctuation (`"tutor."`) misses the fallback
//!    and yields `unknown`. Rust matches whole words, so `"tutor."` still
//!    yields `tutoring`. Reasoning: the fallback's intent is clearly the bare
//!    word; dropping it over a period is a tokenization artifact, not a
//!    signal. Punctuation-robustness keeps the offline path useful with zero
//!    TS changes (TS logic itself is untouched).
//! 2. **Symbol-currency trailing boundary**: TS `/\b…(€|£|₱)…\b/` can never
//!    match a trailing symbol (`€` is a non-word char, so `\b` after it needs
//!    a following word char — `"20€"` alone never matches). Rust requires the
//!    leading boundary for symbols but not the trailing one, so `"20€"`
//!    yields `20`. Reasoning: silently dropping symbol-marked prices over a
//!    regex-class artifact loses real amounts; the leading boundary still
//!    blocks mid-token false positives.
//! 3. **ASCII whitespace/word classes**: `\s`/`\b` are evaluated over ASCII
//!    (`is_ascii_whitespace`, alphanumerics + `_`). Reasoning: markers are
//!    ASCII and user haystacks are short; Unicode-space edge cases are
//!    vanishingly rare and every table stays core-only with zero new deps.

use crate::parser::ParsedEnvelope;

/// Default price amount in USD when no explicit currency-marked number is
/// present (user direction 2026-09-18: "the price should default to 5USD per
/// schema").
///
/// Provenance: `apps/web/src/lib/auth/search-pipeline/reference-phrases.json`
/// `price.decimal` reads "the detected price. defaults to 5 USD". This is a
/// SCHEMA default applied in the parser (not a measurement): deterministic
/// tables carry no numeric confidence (unlike the TS HF path, which scores
/// explicit amounts at 1.0 and absent amounts at 0), so callers must not treat
/// `Some(5.0)` as a detected amount — it means "absent, schema default".
/// Explicit currency-marked numbers (see [`extract_price_amount`]) always
/// override this default. Pairs with the `USD` currency default applied by
/// [`parse_deterministic`].
pub const DEFAULT_PRICE_AMOUNT: f64 = 5.0;

// ---------------------------------------------------------------------------
// Byte-level matching primitives (core-only, no regex crate — zero new deps)
// ---------------------------------------------------------------------------

/// TS `\b` word class: ASCII alphanumerics + `_`. Bytes `>= 0x80` (UTF-8
/// continuation/leading bytes) are never word bytes, so ASCII markers can be
/// scanned byte-wise without ever splitting a multi-byte sequence — an ASCII
/// marker's bytes cannot appear inside one.
fn is_word_byte(b: u8) -> bool {
    b.is_ascii_alphanumeric() || b == b'_'
}

/// First whole-word ASCII case-insensitive occurrence of `word` (TS
/// `/\bword\b/i`). Returns the byte index. `word` must be ASCII (all table
/// words are); the haystack may be arbitrary Unicode.
fn find_word_ci(haystack: &str, word: &str) -> Option<usize> {
    let h = haystack.as_bytes();
    let w = word.as_bytes();
    if w.is_empty() || w.len() > h.len() {
        return None;
    }
    for i in 0..=h.len() - w.len() {
        if !h[i].eq_ignore_ascii_case(&w[0]) {
            continue;
        }
        let mut ok = true;
        for j in 1..w.len() {
            if !h[i + j].eq_ignore_ascii_case(&w[j]) {
                ok = false;
                break;
            }
        }
        if !ok {
            continue;
        }
        let before_ok = i == 0 || !is_word_byte(h[i - 1]);
        let after_ok = i + w.len() == h.len() || !is_word_byte(h[i + w.len()]);
        if before_ok && after_ok {
            return Some(i);
        }
    }
    None
}

/// First whole-word case-SENSITIVE occurrence (TS `/\bUS\b/` — no `i` flag).
/// Used for 2-letter country codes so pronoun `us` never maps to `US`.
fn find_word_case_sensitive(haystack: &str, word: &str) -> Option<usize> {
    let h = haystack.as_bytes();
    let w = word.as_bytes();
    if w.is_empty() || w.len() > h.len() {
        return None;
    }
    for i in 0..=h.len() - w.len() {
        if &h[i..i + w.len()] != w {
            continue;
        }
        let before_ok = i == 0 || !is_word_byte(h[i - 1]);
        let after_ok = i + w.len() == h.len() || !is_word_byte(h[i + w.len()]);
        if before_ok && after_ok {
            return Some(i);
        }
    }
    None
}

/// First `first\s+second` ASCII case-insensitive occurrence with flexible
/// whitespace (TS `/late\s+evening/i`, `/united\s+states/i`,
/// `/next\s+week/i` — none carry `\b`, so no boundary checks, matching TS).
/// Returns `(start, byte_len)` spanning both words.
fn find_ws_flex_ci(haystack: &str, first: &str, second: &str) -> Option<(usize, usize)> {
    let h = haystack.as_bytes();
    let f = first.as_bytes();
    let s = second.as_bytes();
    if f.is_empty() || s.is_empty() || f.len() > h.len() {
        return None;
    }
    let mut i = 0;
    while i + f.len() <= h.len() {
        let mut ok = true;
        for j in 0..f.len() {
            if !h[i + j].eq_ignore_ascii_case(&f[j]) {
                ok = false;
                break;
            }
        }
        if ok {
            let mut k = i + f.len();
            let ws_start = k;
            while k < h.len() && h[k].is_ascii_whitespace() {
                k += 1;
            }
            if k > ws_start && k + s.len() <= h.len() {
                let mut ok2 = true;
                for j in 0..s.len() {
                    if !h[k + j].eq_ignore_ascii_case(&s[j]) {
                        ok2 = false;
                        break;
                    }
                }
                if ok2 {
                    return Some((i, k + s.len() - i));
                }
            }
        }
        i += 1;
    }
    None
}

// ---------------------------------------------------------------------------
// Flat rule tables (exact TS ports — add rows, never branches)
// ---------------------------------------------------------------------------

/// Substring rule table (TS `DeterministicRule`: `lower.includes(marker)`,
/// first-marker-wins in table order — no word boundaries, matching TS).
struct SubstrRule {
    value: &'static str,
    markers: &'static [&'static str],
}

/// Whole-word rule table (TS `RegexRule` with `/\b…\b/i` patterns).
struct WordRule {
    value: &'static str,
    words: &'static [&'static str],
}

/// TS `LANGUAGE_RULES` (markers only — JSON carries codes, not markers).
/// `en` is the default (no markers); detection is substring, as in TS.
const LANGUAGE_ES_MARKERS: &[&str] = &["hola", "gracias", "por favor", "qué"];
const LANGUAGE_FR_MARKERS: &[&str] = &["bonjour", "merci", "quoi"];

/// TS `AUDIENCE_RULES` verbatim.
const AUDIENCE_RULES: &[SubstrRule] = &[
    SubstrRule { value: "kids", markers: &["kid", "kids", "child", "children"] },
    SubstrRule { value: "beginners", markers: &["beginner", "beginners", "starter"] },
    SubstrRule { value: "adults", markers: &["adult", "adults"] },
    SubstrRule {
        value: "professionals",
        markers: &["professional", "professionals", "certified", "expert"],
    },
];

/// TS `URGENCY_RULES` verbatim.
const URGENCY_RULES: &[SubstrRule] = &[
    SubstrRule { value: "urgent", markers: &["urgent", "asap", "immediately", "emergency"] },
    SubstrRule { value: "soon", markers: &["soon", "quickly", "today", "tomorrow"] },
    SubstrRule { value: "flexible", markers: &["flexible", "whenever", "weekend"] },
];

/// TS `TIME_MARKER_RULES` word parts (the `late evening` ws-flex pattern is
/// handled alongside — see [`extract_time`]). Table order kept
/// morning/evening/afternoon as in TS.
const TIME_MARKERS: &[WordRule] = &[
    WordRule { value: "morning", words: &["morning", "early", "am"] },
    WordRule { value: "evening", words: &["evening", "night"] },
    WordRule { value: "afternoon", words: &["afternoon", "pm", "late"] },
];

/// TS `TIME_HOUR_RANGES` verbatim (night 0–4 maps to evening).
const TIME_HOUR_RANGES: &[(&str, u8, u8)] = &[
    ("morning", 5, 11),
    ("afternoon", 12, 17),
    ("evening", 18, 23),
    ("evening", 0, 4),
];

/// TS `TIMEZONE_ABBREVIATIONS` values verbatim (seed, not closed set: `CET`
/// + common US/EU rows are included although absent from the JSON).
const TIMEZONE_ABBR_WORDS: &[&str] = &[
    "EST", "EDT", "CST", "CDT", "MST", "MDT", "PST", "PDT", "CET", "CEST", "GMT", "UTC", "BST",
];

/// TS `CURRENCY_RULES` word parts. Symbols (`$`, `€`, `£`, `₱`, `¥`) are
/// handled alongside as bare-substring patterns (TS has no `\b` on them).
const CURRENCY_WORDS: &[(&str, &[&str])] = &[
    ("USD", &["USD", "dollar", "dollars"]),
    ("EUR", &["EUR", "euro", "euros"]),
    ("GBP", &["GBP", "pound", "pounds"]),
    ("PHP", &["PHP", "peso", "pesos"]),
    ("CAD", &["CAD"]),
    ("MXN", &["MXN"]),
    ("JPY", &["JPY"]),
];

/// TS `CURRENCY_RULES` symbol parts: `(code, symbol)`.
const CURRENCY_SYMBOLS: &[(&str, &str)] = &[
    ("USD", "$"),
    ("EUR", "€"),
    ("GBP", "£"),
    ("PHP", "₱"),
    ("JPY", "¥"),
];

/// TS `WEEKDAY_RULES` verbatim (values are canonical full names).
const WEEKDAY_RULES: &[WordRule] = &[
    WordRule { value: "Monday", words: &["monday", "mon"] },
    WordRule { value: "Tuesday", words: &["tuesday", "tue", "tues"] },
    WordRule { value: "Wednesday", words: &["wednesday", "wed"] },
    WordRule { value: "Thursday", words: &["thursday", "thu", "thur"] },
    WordRule { value: "Friday", words: &["friday", "fri"] },
    WordRule { value: "Saturday", words: &["saturday", "sat"] },
    WordRule { value: "Sunday", words: &["sunday", "sun"] },
];

/// TS `RELATIVE_DAY_RULES` word parts (`next week` is ws-flex — handled
/// alongside, as in TS).
const RELATIVE_WORDS: &[WordRule] = &[
    WordRule { value: "today", words: &["today"] },
    WordRule { value: "tomorrow", words: &["tomorrow"] },
    WordRule { value: "weekend", words: &["weekend"] },
];

/// TS `PRICE_AMOUNT_REGEX` word-currency alternatives verbatim
/// (`USD|dollars?|euros?|€|£|₱|pesos?|pounds?` — note: only these markers
/// count; `EUR`/`GBP`/`CAD`/`JPY` codes do NOT mark an amount in TS).
const PRICE_WORD_CURRENCIES: &[&str] = &[
    "USD", "dollar", "dollars", "euro", "euros", "peso", "pesos", "pound", "pounds",
];

/// TS `PRICE_AMOUNT_REGEX` symbol-currency alternatives verbatim.
const PRICE_SYMBOL_CURRENCIES: &[&str] = &["€", "£", "₱"];

// ---------------------------------------------------------------------------
// Earliest-match composition (TS `findEarliestRegexMatch`: leftmost wins,
// longer wins ties — a single flat comparison, no per-value branches)
// ---------------------------------------------------------------------------

/// Returns true when `(start, len)` beats the running best.
fn beats_best(start: usize, len: usize, best: &Option<(usize, usize)>) -> bool {
    match best {
        None => true,
        Some((bs, bl)) => start < *bs || (start == *bs && len > *bl),
    }
}

/// Earliest whole-word ci match across a value→words table.
/// Returns `(value, start, byte_len)`.
fn earliest_word_table(haystack: &str, table: &[WordRule]) -> Option<(&'static str, usize, usize)> {
    let mut best: Option<(&'static str, usize, usize)> = None;
    for rule in table {
        for word in rule.words {
            if let Some(start) = find_word_ci(haystack, word) {
                let replace = match best {
                    None => true,
                    Some((_, bs, bl)) => start < bs || (start == bs && word.len() > bl),
                };
                if replace {
                    best = Some((rule.value, start, word.len()));
                }
            }
        }
    }
    best
}

// ---------------------------------------------------------------------------
// Clock scanner (TS `CLOCK_REGEX` + `parseClock`: 1–2 digits, optional
// `:DD`, optional whitespace, `am`/`pm` with trailing word boundary;
// hour 1–12, minute 0–59; leftmost match wins)
// ---------------------------------------------------------------------------

/// Try to parse a clock starting exactly at byte `pos` (caller advances
/// `pos` for leftmost semantics). Returns `(hour24, minute, end_exclusive)`.
fn clock_at(h: &[u8], pos: usize) -> Option<(u8, u8, usize)> {
    // Greedy 2-digit first with 1-digit backtrack — mirrors `\d{1,2}`.
    for nlen in [2usize, 1usize] {
        if pos + nlen > h.len() {
            continue;
        }
        if !h[pos..pos + nlen].iter().all(|b| b.is_ascii_digit()) {
            continue;
        }
        let hour12: u32 = std::str::from_utf8(&h[pos..pos + nlen]).ok()?.parse().ok()?;
        if !(1..=12).contains(&hour12) {
            continue;
        }
        let mut k = pos + nlen;
        let mut minute: u32 = 0;
        if k < h.len() && h[k] == b':' {
            // Optional `:DD` group: colon without exactly-2 following digits
            // means the group does not participate (then `:` fails the
            // am/pm match below, as in TS).
            if k + 3 > h.len() || !h[k + 1].is_ascii_digit() || !h[k + 2].is_ascii_digit() {
                continue;
            }
            minute = (u32::from(h[k + 1] - b'0')) * 10 + u32::from(h[k + 2] - b'0');
            if minute > 59 {
                continue;
            }
            k += 3;
        }
        while k < h.len() && h[k].is_ascii_whitespace() {
            k += 1;
        }
        if k + 2 > h.len() {
            continue;
        }
        let ap = [h[k].to_ascii_lowercase(), h[k + 1].to_ascii_lowercase()];
        let is_pm = ap == [b'p', b'm'];
        if ap != [b'a', b'm'] && !is_pm {
            continue;
        }
        let end = k + 2;
        // TS trailing `\b` after `(am|pm)`.
        if end < h.len() && is_word_byte(h[end]) {
            continue;
        }
        let hour24 = if is_pm { (hour12 % 12) + 12 } else { hour12 % 12 } as u8;
        return Some((hour24, minute as u8, end));
    }
    None
}

/// Leftmost clock match: `(hour24, minute, "HH:MM", start, byte_len)`.
fn find_clock(haystack: &str) -> Option<(u8, u8, String, usize, usize)> {
    let h = haystack.as_bytes();
    for pos in 0..h.len() {
        if !h[pos].is_ascii_digit() {
            continue;
        }
        if let Some((hour24, minute, end)) = clock_at(h, pos) {
            let text = format!("{hour24:02}:{minute:02}");
            return Some((hour24, minute, text, pos, end - pos));
        }
    }
    None
}

// ---------------------------------------------------------------------------
// Region/City + UTC-offset scanners (TS `REGION_CITY_REGEX`,
// `UTC_OFFSET_REGEX`)
// ---------------------------------------------------------------------------

/// First `Region/City` match (TS `/[A-Z][a-z]+[A-Za-z]*\/[A-Za-z_]+/`).
/// Returns `(start, byte_len)`; the value is the verbatim slice.
fn find_region_city(haystack: &str) -> Option<(usize, usize)> {
    let h = haystack.as_bytes();
    for (i, &b) in h.iter().enumerate() {
        if b != b'/' {
            continue;
        }
        let mut l = i;
        while l > 0 && h[l - 1].is_ascii_alphabetic() {
            l -= 1;
        }
        let mut r = i + 1;
        while r < h.len() && (h[r].is_ascii_alphabetic() || h[r] == b'_') {
            r += 1;
        }
        if l >= i || r <= i + 1 {
            continue;
        }
        // Leftmost valid start within the letter run: first `s` with
        // `[A-Z][a-z]` at `s, s+1` (rest is letters by construction).
        // Mirrors the regex engine's leftmost-start semantics for inputs
        // like `XXAsia/Manila` (matches `Asia/Manila` at the inner start).
        let mut s = l;
        loop {
            if s + 1 < i && h[s].is_ascii_uppercase() && h[s + 1].is_ascii_lowercase() {
                return Some((s, r - s));
            }
            s += 1;
            if s + 1 >= i {
                break;
            }
        }
    }
    None
}

/// First `UTC±N`/`GMT±N(:MM)` match (TS
/// `/(?:UTC|GMT)\s*[+-]\s*\d{1,2}(?::?\d{2})?/i`). Returns
/// `(start, byte_len)`; the value is derived uppercased-spaceless by the
/// caller.
fn find_utc_offset(haystack: &str) -> Option<(usize, usize)> {
    let h = haystack.as_bytes();
    if h.len() < 4 {
        return None;
    }
    let mut i = 0;
    while i + 3 <= h.len() {
        let tri = [h[i].to_ascii_lowercase(), h[i + 1].to_ascii_lowercase(), h[i + 2].to_ascii_lowercase()];
        if tri != [b'u', b't', b'c'] && tri != [b'g', b'm', b't'] {
            i += 1;
            continue;
        }
        let mut k = i + 3;
        while k < h.len() && h[k].is_ascii_whitespace() {
            k += 1;
        }
        if k >= h.len() || (h[k] != b'+' && h[k] != b'-') {
            i += 1;
            continue;
        }
        k += 1;
        while k < h.len() && h[k].is_ascii_whitespace() {
            k += 1;
        }
        let mut dlen = 0;
        while dlen < 2 && k + dlen < h.len() && h[k + dlen].is_ascii_digit() {
            dlen += 1;
        }
        if dlen == 0 {
            i += 1;
            continue;
        }
        k += dlen;
        // Optional `(:? + 2 digits)` group (colon itself optional).
        if k < h.len() && h[k] == b':' {
            if k + 3 <= h.len() && h[k + 1].is_ascii_digit() && h[k + 2].is_ascii_digit() {
                k += 3;
            }
        } else if k + 2 <= h.len() && h[k].is_ascii_digit() && h[k + 1].is_ascii_digit() {
            k += 2;
        }
        return Some((i, k - i));
    }
    None
}

// ---------------------------------------------------------------------------
// Public extractors (one per TS export — each a flat table scan)
// ---------------------------------------------------------------------------

/// TS `extractTime`: clock hour wins via the flat hour-range table;
/// otherwise the JSON-aligned marker table (`late evening` beats bare `late`
/// through longer-wins ties).
pub fn extract_time(haystack: &str) -> Option<String> {
    if let Some((hour24, _, _, _, _)) = find_clock(haystack) {
        for (value, min, max) in TIME_HOUR_RANGES {
            if (*min..=*max).contains(&hour24) {
                return Some((*value).to_string());
            }
        }
    }
    let mut best: Option<(&str, usize, usize)> = None;
    if let Some((value, start, len)) = earliest_word_table(haystack, TIME_MARKERS) {
        best = Some((value, start, len));
    }
    if let Some((start, len)) = find_ws_flex_ci(haystack, "late", "evening")
        && beats_best(start, len, &best.map(|(_, s, l)| (s, l)))
    {
        best = Some(("evening", start, len));
    }
    best.map(|(v, _, _)| v.to_string())
}

/// TS `extractLanguage`: `en` default, explicit `es`/`fr`, `mixed` on
/// co-occurrence. Single tuple match — no per-language branches.
pub fn extract_language(haystack: &str) -> &'static str {
    let lower = haystack.to_lowercase();
    let es = LANGUAGE_ES_MARKERS.iter().any(|m| lower.contains(m));
    let fr = LANGUAGE_FR_MARKERS.iter().any(|m| lower.contains(m));
    match (es, fr) {
        (false, false) => "en",
        (true, false) => "es",
        (false, true) => "fr",
        (true, true) => "mixed",
    }
}

/// Shared substring-table scan (TS `extractByRules`: first-marker-wins in
/// table order over `lower.includes(marker)`).
fn extract_by_substr_rules(lower: &str, rules: &[SubstrRule]) -> Option<&'static str> {
    for rule in rules {
        for marker in rule.markers {
            if lower.contains(marker) {
                return Some(rule.value);
            }
        }
    }
    None
}

/// TS audience deterministic field.
pub fn extract_audience(haystack: &str) -> Option<String> {
    let lower = haystack.to_lowercase();
    extract_by_substr_rules(&lower, AUDIENCE_RULES).map(str::to_string)
}

/// TS urgency deterministic field.
pub fn extract_urgency(haystack: &str) -> Option<String> {
    let lower = haystack.to_lowercase();
    extract_by_substr_rules(&lower, URGENCY_RULES).map(str::to_string)
}

/// TS `extractTimezone`: earliest win across abbreviations, `Region/City`,
/// and `UTC±N` offsets (longer wins ties).
pub fn extract_timezone(haystack: &str) -> Option<String> {
    // Single running best (span + value together, so no write-only state).
    let mut best: Option<(usize, usize, String)> = None;
    let mut consider = |start: usize, len: usize, value: String| {
        let replace = match &best {
            None => true,
            Some((bs, bl, _)) => start < *bs || (start == *bs && len > *bl),
        };
        if replace {
            best = Some((start, len, value));
        }
    };

    for abbr in TIMEZONE_ABBR_WORDS {
        if let Some(start) = find_word_ci(haystack, abbr) {
            // Canonical upper form (TS table values are already upper).
            consider(start, abbr.len(), (*abbr).to_string());
        }
    }
    if let Some((start, len)) = find_region_city(haystack) {
        // Verbatim match (span sits on ASCII bounds, always sliceable).
        consider(start, len, haystack[start..start + len].to_string());
    }
    if let Some((start, len)) = find_utc_offset(haystack) {
        // Uppercased spaceless form (TS `.toUpperCase().replace(/\s+/g,'')`).
        let raw = &haystack[start..start + len];
        consider(
            start,
            len,
            raw.chars().filter(|c| !c.is_whitespace()).collect::<String>().to_ascii_uppercase(),
        );
    }
    best.map(|(_, _, value)| value)
}

/// TS `extractDateTime`: `"{day} {HH:MM}"`, time-only, day-only, or `None`.
pub fn extract_datetime(haystack: &str) -> Option<String> {
    let clock = find_clock(haystack);
    let time_text = clock.as_ref().map(|(_, _, text, _, _)| text.clone());

    let mut day: Option<(String, usize, usize)> = None;
    if let Some((value, start, len)) = earliest_word_table(haystack, WEEKDAY_RULES) {
        day = Some((value.to_string(), start, len));
    }
    if let Some((value, start, len)) = earliest_word_table(haystack, RELATIVE_WORDS) {
        let replace = match &day {
            None => true,
            Some((_, bs, bl)) => start < *bs || (start == *bs && len > *bl),
        };
        if replace {
            day = Some((value.to_string(), start, len));
        }
    }
    if let Some((start, len)) = find_ws_flex_ci(haystack, "next", "week") {
        let replace = match &day {
            None => true,
            Some((_, bs, bl)) => start < *bs || (start == *bs && len > *bl),
        };
        if replace {
            day = Some(("next week".to_string(), start, len));
        }
    }

    match (time_text, day) {
        (Some(t), Some((d, _, _))) => Some(format!("{d} {t}")),
        (Some(t), None) => Some(t),
        (None, Some((d, _, _))) => Some(d),
        (None, None) => None,
    }
}

/// TS `extractCurrencyCode`: explicit code or `None` (the caller applies the
/// `USD` default — see [`parse_deterministic`]).
pub fn extract_currency_code(haystack: &str) -> Option<String> {
    let mut best: Option<(&str, usize, usize)> = None;
    for (code, words) in CURRENCY_WORDS {
        for word in *words {
            if let Some(start) = find_word_ci(haystack, word) {
                let replace = match best {
                    None => true,
                    Some((_, bs, bl)) => start < bs || (start == bs && word.len() > bl),
                };
                if replace {
                    best = Some((code, start, word.len()));
                }
            }
        }
    }
    for (code, symbol) in CURRENCY_SYMBOLS {
        if let Some(start) = haystack.find(symbol) {
            let replace = match best {
                None => true,
                Some((_, bs, bl)) => start < bs || (start == bs && symbol.len() > bl),
            };
            if replace {
                best = Some((code, start, symbol.len()));
            }
        }
    }
    best.map(|(code, _, _)| (*code).to_string())
}

/// TS `extractCountry`: `US`/`CA`/`MX` seed. Two-letter codes match
/// case-sensitive uppercase with word boundaries (pronoun `us` never
/// matches); full names match case-insensitively.
pub fn extract_country(haystack: &str) -> Option<String> {
    let mut best: Option<(&str, usize, usize)> = None;
    let mut consider = |code: &'static str, start: usize, len: usize| {
        let replace = match best {
            None => true,
            Some((_, bs, bl)) => start < bs || (start == bs && len > bl),
        };
        if replace {
            best = Some((code, start, len));
        }
    };

    if let Some(start) = find_word_ci(haystack, "USA") {
        consider("US", start, 3);
    }
    if let Some(start) = find_word_case_sensitive(haystack, "US") {
        consider("US", start, 2);
    }
    if let Some((start, len)) = find_ws_flex_ci(haystack, "united", "states") {
        consider("US", start, len);
    }
    if let Some(start) = find_word_ci(haystack, "Canada") {
        consider("CA", start, 6);
    }
    if let Some(start) = find_word_case_sensitive(haystack, "CA") {
        consider("CA", start, 2);
    }
    if let Some(start) = find_word_ci(haystack, "Mexico") {
        consider("MX", start, 6);
    }
    if let Some(start) = find_word_case_sensitive(haystack, "MX") {
        consider("MX", start, 2);
    }
    best.map(|(code, _, _)| (*code).to_string())
}

/// Parse `\d+(\.\d{1,2})?` at `pos` (TS number shape). Returns
/// `(value, end_exclusive)`; a bare trailing `.` is left unmatched, and
/// `20.500` yields `20.50` (first two decimals), mirroring the regex.
fn parse_amount_number(h: &[u8], pos: usize) -> Option<(f64, usize)> {
    let mut k = pos;
    while k < h.len() && h[k].is_ascii_digit() {
        k += 1;
    }
    if k == pos {
        return None;
    }
    let mut end = k;
    if k < h.len() && h[k] == b'.' {
        let mut f = 0;
        while f < 2 && k + 1 + f < h.len() && h[k + 1 + f].is_ascii_digit() {
            f += 1;
        }
        if f >= 1 {
            end = k + 1 + f;
        }
    }
    let value: f64 = std::str::from_utf8(&h[pos..end]).ok()?.parse().ok()?;
    if !value.is_finite() {
        return None;
    }
    Some((value, end))
}

/// TS `extractPriceAmount`: first currency-marked number or `None`. The
/// currency marker requirement keeps clocks (`6PM`) and bare counts from
/// fabricating prices. Two alternatives, leftmost wins: `$` + number, or
/// word-boundary number + currency word/symbol.
pub fn extract_price_amount(haystack: &str) -> Option<f64> {
    let h = haystack.as_bytes();
    let mut i = 0;
    while i < h.len() {
        // Alternative 1: `$` + optional whitespace + number (no boundaries).
        if h[i] == b'$' {
            let mut k = i + 1;
            while k < h.len() && h[k].is_ascii_whitespace() {
                k += 1;
            }
            if let Some((value, _)) = parse_amount_number(h, k) {
                return Some(value);
            }
        }
        // Alternative 2: word-boundary number + whitespace + currency.
        if h[i].is_ascii_digit()
            && (i == 0 || !is_word_byte(h[i - 1]))
            && let Some((value, kend)) = parse_amount_number(h, i)
        {
            let mut k = kend;
            while k < h.len() && h[k].is_ascii_whitespace() {
                k += 1;
            }
            // Word currencies (ci) with TS trailing `\b`.
            for word in PRICE_WORD_CURRENCIES {
                let w = word.as_bytes();
                if k + w.len() <= h.len()
                    && h[k..k + w.len()].iter().zip(w.iter()).all(|(a, b)| a.eq_ignore_ascii_case(b))
                    && (k + w.len() == h.len() || !is_word_byte(h[k + w.len()]))
                {
                    return Some(value);
                }
            }
            // Symbol currencies: leading position is exact; the trailing
            // `\b` is intentionally NOT required (see module docs —
            // TS `\b` after a non-word symbol can never match `"20€"`).
            for symbol in PRICE_SYMBOL_CURRENCIES {
                if haystack[k..].starts_with(symbol) {
                    return Some(value);
                }
            }
        }
        i += 1;
    }
    None
}

// ---------------------------------------------------------------------------
// Composition: filtered text → envelope (flat, one line per field)
// ---------------------------------------------------------------------------

/// Build the deterministic envelope from already-PII-filtered text.
///
/// Each field is one independent extractor call — no branching between
/// stages. `service_type`/`subject` use the lexical fallback
/// (`client-pipeline.ts` `lexicalFallbackIntent` values); `currency` defaults
/// to `USD`; `price` stays `None` (similarity-only in TS — see module docs);
/// `price_amount` defaults to [`DEFAULT_PRICE_AMOUNT`] (`Some(5.0)`) when no
/// explicit currency-marked number is present (schema default, not a
/// measurement — deterministic tables have no numeric confidence; explicit
/// amounts override); `vertical`/`preferences` stay `None` (no deterministic
/// source).
pub fn parse_deterministic(filtered_text: &str) -> ParsedEnvelope {
    ParsedEnvelope {
        service_type: Some(
            if find_word_ci(filtered_text, "tutor").is_some() {
                "tutoring"
            } else {
                "unknown"
            }
            .to_string(),
        ),
        subject: Some(
            if find_word_ci(filtered_text, "math").is_some() {
                "math"
            } else {
                "general"
            }
            .to_string(),
        ),
        time: extract_time(filtered_text),
        language: Some(extract_language(filtered_text).to_string()),
        audience: extract_audience(filtered_text),
        urgency: extract_urgency(filtered_text),
        timezone: extract_timezone(filtered_text),
        currency: Some(extract_currency_code(filtered_text).unwrap_or_else(|| "USD".to_string())),
        country: extract_country(filtered_text),
        vertical: None,
        preferences: None,
        date_time: extract_datetime(filtered_text),
        price: None,
        price_amount: Some(
            extract_price_amount(filtered_text).unwrap_or(DEFAULT_PRICE_AMOUNT),
        ),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    // --- time (TS full-coverage spec cases) ---

    #[test]
    fn time_markers_align_to_json_no_drift() {
        assert_eq!(extract_time("meet in the morning").as_deref(), Some("morning"));
        assert_eq!(extract_time("meet early").as_deref(), Some("morning"));
        assert_eq!(extract_time("evening session").as_deref(), Some("evening"));
        assert_eq!(extract_time("late appointment").as_deref(), Some("afternoon"));
        assert_eq!(extract_time("find tutor for math"), None);
    }

    #[test]
    fn time_clock_hour_wins_over_markers() {
        // 6PM is evening (18h), not afternoon — the bare `pm` marker loses.
        assert_eq!(extract_time("10AM session").as_deref(), Some("morning"));
        assert_eq!(extract_time("4PM today").as_deref(), Some("afternoon"));
        assert_eq!(extract_time("6PM session").as_deref(), Some("evening"));
        assert_eq!(extract_time("late evening session").as_deref(), Some("evening"));
    }

    #[test]
    fn time_short_markers_need_word_boundaries() {
        // `exams` must not trip bare `am`; `find tutor` has no time at all.
        assert_eq!(extract_time("Friday exams"), None);
        assert_eq!(extract_time("I am happy"), Some("morning".to_string()));
    }

    // --- language (flat, no per-language branches) ---

    #[test]
    fn language_default_and_mixed() {
        assert_eq!(extract_language("find tutor for math"), "en");
        assert_eq!(extract_language("hola tutor"), "es");
        assert_eq!(extract_language("bonjour tutor"), "fr");
        assert_eq!(extract_language("hola bonjour tutor"), "mixed");
        // `Latin` carries no es/fr marker — stays `en`.
        assert_eq!(extract_language("Math tutor for Friday exams, Latin"), "en");
    }

    // --- audience / urgency tables ---

    #[test]
    fn audience_urgency_tables() {
        assert_eq!(extract_audience("tutor for kids").as_deref(), Some("kids"));
        assert_eq!(extract_audience("beginner course").as_deref(), Some("beginners"));
        assert_eq!(extract_audience("certified expert").as_deref(), Some("professionals"));
        assert_eq!(extract_audience("find tutor for math"), None);
        assert_eq!(extract_urgency("urgent help").as_deref(), Some("urgent"));
        assert_eq!(extract_urgency("need it tomorrow").as_deref(), Some("soon"));
        assert_eq!(extract_urgency("flexible weekend").as_deref(), Some("flexible"));
        assert_eq!(extract_urgency("find tutor for math"), None);
    }

    // --- timezone (CET seed coverage) ---

    #[test]
    fn timezone_detects_cet_and_seeds() {
        assert_eq!(extract_timezone("session at 6PM CET").as_deref(), Some("CET"));
        assert_eq!(extract_timezone("session at 6PM EST").as_deref(), Some("EST"));
        assert_eq!(extract_timezone("session PDT").as_deref(), Some("PDT"));
        assert_eq!(
            extract_timezone("session in Asia/Manila").as_deref(),
            Some("Asia/Manila")
        );
        assert_eq!(extract_timezone("session UTC+8").as_deref(), Some("UTC+8"));
        assert_eq!(extract_timezone("find tutor for math"), None);
    }

    #[test]
    fn timezone_earliest_wins() {
        // Both present: the leftmost abbreviation wins (EST before CET).
        assert_eq!(
            extract_timezone("6PM EST/CET").as_deref(),
            Some("EST")
        );
    }

    // --- date_time ---

    #[test]
    fn datetime_clock_plus_day_anchor() {
        assert_eq!(extract_datetime("session 6PM").as_deref(), Some("18:00"));
        assert_eq!(extract_datetime("Friday 6PM").as_deref(), Some("Friday 18:00"));
        assert_eq!(extract_datetime("4PM today").as_deref(), Some("today 16:00"));
        assert_eq!(extract_datetime("tomorrow").as_deref(), Some("tomorrow"));
        assert_eq!(extract_datetime("next week").as_deref(), Some("next week"));
        assert_eq!(extract_datetime("find tutor for math"), None);
    }

    // --- currency / price amount ---

    #[test]
    fn currency_explicit_or_none() {
        assert_eq!(extract_currency_code("find tutor"), None);
        assert_eq!(extract_currency_code("tutor $20").as_deref(), Some("USD"));
        assert_eq!(extract_currency_code("tutor 20 EUR").as_deref(), Some("EUR"));
    }

    #[test]
    fn price_amount_needs_marker_clocks_never_fabricate() {
        assert_eq!(extract_price_amount("tutor $20"), Some(20.0));
        assert_eq!(extract_price_amount("tutor 20 USD"), Some(20.0));
        assert_eq!(extract_price_amount("tutor 6PM"), None);
        assert_eq!(extract_price_amount("find tutor"), None);
    }

    // --- country (case-sensitive codes) ---

    #[test]
    fn country_codes_without_pronoun_false_positives() {
        assert_eq!(extract_country("tutor in US").as_deref(), Some("US"));
        assert_eq!(extract_country("tutor in Canada").as_deref(), Some("CA"));
        assert_eq!(extract_country("tutor in MX").as_deref(), Some("MX"));
        assert_eq!(extract_country("tutor for us"), None);
        assert_eq!(extract_country("find tutor for math"), None);
    }

    // --- lexical service/subject fallback ---

    #[test]
    fn lexical_service_subject_fallback() {
        let env = parse_deterministic("need a tutor for math tomorrow");
        assert_eq!(env.service_type.as_deref(), Some("tutoring"));
        assert_eq!(env.subject.as_deref(), Some("math"));
        let env = parse_deterministic("looking for cooking classes");
        assert_eq!(env.service_type.as_deref(), Some("unknown"));
        assert_eq!(env.subject.as_deref(), Some("general"));
    }

    #[test]
    fn lexical_fallback_survives_trailing_punctuation() {
        // Divergence from TS whitespace-split tokens (documented): `tutor.`
        // still counts as the bare word.
        let env = parse_deterministic("I need a tutor.");
        assert_eq!(env.service_type.as_deref(), Some("tutoring"));
    }

    // --- full composition ---

    #[test]
    fn full_example_carries_deterministic_fields() {
        let env = parse_deterministic("Math tutor for Friday exams, Latin, 6PM EST");
        assert_eq!(env.service_type.as_deref(), Some("tutoring"));
        assert_eq!(env.subject.as_deref(), Some("math"));
        assert_eq!(env.time.as_deref(), Some("evening"));
        assert_eq!(env.timezone.as_deref(), Some("EST"));
        assert_eq!(env.date_time.as_deref(), Some("Friday 18:00"));
        // No explicit currency marker → USD default; Latin → en.
        assert_eq!(env.currency.as_deref(), Some("USD"));
        assert_eq!(env.language.as_deref(), Some("en"));
        // Similarity-only price stays None (documented TS-only gap).
        assert_eq!(env.price, None);
        // No currency-marked number → schema default 5.0 USD (user 2026-09-18,
        // provenance `reference-phrases.json` price.decimal; not a measurement).
        assert_eq!(env.price_amount, Some(DEFAULT_PRICE_AMOUNT));
        assert_eq!(env.price_amount, Some(5.0));
    }

    #[test]
    fn price_amount_defaults_to_five_usd_when_absent() {
        // Absent → schema default (with the USD currency default); clocks and
        // bare counts never fabricate at the extractor level, so the envelope
        // carries the default, not the clock number.
        for text in ["find tutor for math", "tutor 6PM", "Friday exams"] {
            assert_eq!(extract_price_amount(text), None, "extractor: {text}");
            let env = parse_deterministic(text);
            assert_eq!(env.price_amount, Some(5.0), "envelope default: {text}");
            assert_eq!(
                env.currency.as_deref(),
                Some("USD"),
                "default pairs with USD: {text}"
            );
        }
    }

    #[test]
    fn price_amount_explicit_overrides_default() {
        // Explicit currency-marked numbers override the 5.0 default.
        for (text, expected) in [
            ("tutor $20", 20.0),
            ("tutor 20 USD", 20.0),
            ("tutor 20€", 20.0),
        ] {
            assert_eq!(extract_price_amount(text), Some(expected));
            let env = parse_deterministic(text);
            assert_eq!(env.price_amount, Some(expected), "explicit wins: {text}");
        }
    }

    #[test]
    fn envelope_serializes_to_camelcase_json() {
        let env = parse_deterministic("tutor math Friday 6PM $20");
        let json = serde_json::to_string(&env).unwrap();
        assert!(json.contains("\"serviceType\""), "camelCase keys, got: {json}");
        assert!(json.contains("\"dateTime\":\"Friday 18:00\""), "got: {json}");
        assert!(json.contains("\"priceAmount\":20.0"), "got: {json}");
        assert!(json.contains("\"currency\":\"USD\""), "got: {json}");
    }
}
