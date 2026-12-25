# Flow tests

Each branch of the flow view ([docs/architecture](architecture/README.md#one-request)) has a test that runs the whole gateway: the key check, the router, mock backends for the GPU and the fallback, and a fake GPU state (`wake.Fake`). They are in `internal/api/flow_test.go` and run with `make test` (race detector on).

| Flow step | Branch | Test |
|---|---|---|
| ① | Missing or wrong key → 401; no backend reached, no wake | `TestFlowAuth` |
| ② → ③ → ⑥ | Warm path: READY → GPU, `X-Vramless-Backend: gpu`, cold wait 0 | `TestFlowWarm` |
| ② | Model the stack doesn't serve → 404 | `TestFlowUnknownModel` |
| ⑦ → ⑪ | Cold + wait: one wake, the request waits for READY, then the GPU answers; the wait shows in `X-Vramless-Cold-Wait-Ms` | `TestFlowColdWait` |
| ⑪ | Cold + wait, streamed: an SSE comment every keepalive interval; backend and wait come as trailers | `TestFlowColdWaitKeepalive` |
| ⑪ | Cold + wait past `wait_timeout`: 503 + `Retry-After`, or an SSE error event once the stream has started | `TestFlowColdWaitTimeout` |
| ⑦ → error | Cold + error: 503 + `Retry-After` at once, GPU woken | `TestFlowColdError` |
| ⑩ → ⑫ | Cold + fallback: the fallback answers, GPU woken; the GPU answers once READY | `TestFlowColdFallback` |
| ⑩ | Fallback policy with no fallback backend → 503 | `TestFlowColdFallbackWithoutBackend` |
| ⑮ | Draining: new requests follow the cold policy (fallback, error, wait for the replacement); no wake | `TestFlowDraining` |
| ⑯ no | Break before the first token (broken stream, agent 503, no connection) → retried on the fallback; a 400 isn't retried | `TestFlowBreakBeforeFirstToken` |
| ⑯ yes | Break after the first token → SSE error event, closed, no `[DONE]`, no retry | `TestFlowBreakAfterFirstToken` |
| — | Overload: `inflight >= max_concurrency` → fallback; without a fallback the GPU takes it | `TestFlowOverload` |
| ⑦ | 100 concurrent cold requests → exactly one wake, all answered once READY; a new cold period wakes once more | `TestFlowOneWakeForConcurrentColdRequests` |

The router's own rules (wake retried after a failed `Wake`, a wait that sees COLD again wakes again, keepalives only on streams, which errors are retryable) are unit-tested in `internal/router/router_test.go`.
