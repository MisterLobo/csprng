# Spike Before ML Model Replacement

## Pattern

When replacing an ML model (LLM, embedder, classifier) with a different architecture, run a time-boxed research spike BEFORE committing to the replacement. The spike validates that the replacement can actually produce the required output.

## Why

The user asked: "do a spike first before full replacement." The alternative — full integration of a new model into the production pipeline — is expensive. If the new model can't produce the required output format or accuracy, that cost is wasted.

## When

- Proposed replacement of a model that produces structured output (JSON, typed fields)
- The current model is slow/expensive but produces correct output
- A third-party or off-the-shelf model is proposed as a drop-in replacement
- Multilingual or cross-domain generalization is required

## What to Validate in the Spike

1. Load the candidate model using the library/runtime that will actually be used in production
2. Run it on representative inputs from the target domain (not just the library's demo data)
3. Check the output produces every required field with correct values
4. Measure per-language accuracy if multilingual is required
5. Measure latency on the target hardware (CPU for wasm/browser, GPU for server)
6. Try the simplest possible integration — if it needs custom fine-tuning or post-processing, the replacement may not be worth it

## Time-Box

2-3 hours max. If the approach clearly fails within that window, report the negative result and move on. Do not keep iterating.

## Output

Report: per-field accuracy, latency, languages tested, whether the assembled output matches the required contract, and a clear verdict (adopt / hybrid / stay with current model) with evidence. Files saved in `tmp/` (gitignored).

## Decisionisions to Record

- Whether the spike validated the replacement or invalidated it
- The specific failure modes if invalidated (e.g., "serviceType zero-shot fails for non-English")
- The cost of fine-tuning if that's required (ongoing maintenance, training data)
- A hybrid approach if a partial replacement makes sense (e.g., replace embeddings but keep LLM for parsing)
