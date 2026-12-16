# AI providers and shadow checks

AI is optional. Enabled model checks send changed files, patches, the configured rule and optional repository context to your chosen endpoint. Keep secrets out of all four. An unavailable model, an invalid verdict or an exhausted budget produces a check error. GitHub auto-approval still requires deterministic evidence and the existing low-risk gate.

## Choose a provider

The default `AI_PROVIDER=responses` uses OpenAI Responses via `OPENAI_BASE_URL`. For an OpenAI-compatible Chat Completions server on the same host as a native runner, use these example settings.

```dotenv
AI_PROVIDER=chat
OPENAI_CHAT_BASE_URL=http://127.0.0.1:11434/v1
OPENAI_MODEL=your-installed-model
OPENAI_API_KEY=local-only
AI_MAX_OUTPUT_TOKENS=1200
AI_MAX_REVIEW_TOKENS=80000
```

Use a dedicated key. A dummy value is appropriate only for a local service that ignores authentication. Chat requires HTTPS except on loopback. Inside a container, loopback means that container's network namespace. For a separate service, use its trusted HTTPS URL. Always specify the chat URL for local processing. The default destination is OpenAI.

Mount an optional read-only `AI_CONTEXT_FILE` with an exact repository to text mapping such as `{"team/repository":"Review changes against the public REST v2 contract."}`. The file limit is 1 MiB and each selected entry is limited to 8192 bytes. Reload settings by restarting the runner. No pull request content is used to configure provider destinations.

## Budget and trial runs

Each review reserves one token per input byte plus 256 for framing and the full output cap per call. Reservations include failed calls. Set `AI_MAX_COST_MICROUSD` to an estimated per-review limit in millionths of a US dollar. Supply both `AI_INPUT_USD_PER_MILLION` and `AI_OUTPUT_USD_PER_MILLION` as positive integer dollars per million tokens, rounding rates up. For example, 100000 microdollars is $0.10. These are preflight estimates. Actual provider tokenization, hidden tokens, rates and billing can vary. Enforce account-wide quotas at your provider. Each simulation, CLI review or suggestion has its own budget.

Set `SHADOW_CHECKS_FILE` to a read-only JSON array with up to 50 distinct v1 checks, for example

```json
[{"apiVersion":"v1","id":"trial-size","name":"Small patches","revision":1,"kind":"lines","rule":"50","enabled":true}]
```

Shadow checks run after enforced checks using the remaining AI budget. Their findings appear in report field `Shadow` and in the dashboard. They can add latency and send data to external providers. They do not change gate decisions. Treat all files as operator-managed across the entire installation.

Editors and administrators can request a draft via `POST /api/v1/suggest` with `{"goal":"Flag edits to deployment files"}`. Review the disabled draft, simulate changes, then explicitly save and enable a revision. Suggestions do not write to storage. Use the existing feedback view to record false positives on enforced findings.
