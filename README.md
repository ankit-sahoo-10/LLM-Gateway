# LLM Gateway

A single OpenAI-compatible endpoint in front of multiple LLM providers, written in Go.
It routes each request to the right provider, rate-limits clients with a Redis token
bucket, answers repeat questions from a semantic cache, and exports latency, token
throughput and cost metrics to Prometheus and traces to Jaeger via OpenTelemetry.

```
                    ┌────────────────────────── LLM Gateway (Go) ───────────────────────────┐
 client ──POST──►   │ rate limit ──► semantic cache ──► router ──► provider ──► OpenAI      │
 /v1/chat/          │ (Redis Lua)    (Redis)           (model     adapters ──► Gemini       │
 completions        │                                   prefix)            ──► mock         │
                    │        metrics ──► /metrics ◄── Prometheus                            │
                    │        spans   ──► OTLP     ──► Jaeger                                │
                    └───────────────────────────────────────────────────────────────────────┘
```

## Features

- **One API, many providers.** Clients send OpenAI-style chat requests; the gateway
  picks the provider from the model name (`gpt-*`, `o1/o3/o4*` → OpenAI, `gemini-*` →
  Gemini, `mock*` → built-in mock) and converts to and from Gemini's format.
- **Fallback.** If a provider returns 429 or 5xx, the request is retried once on
  `FALLBACK_MODEL`. Client errors (400, 401…) are returned as they are.
- **Distributed rate limiting.** A token bucket per client (API key hash, or IP),
  evaluated atomically in Redis by a Lua script that uses Redis' own clock, so any
  number of gateway instances share one limit. Fails open if Redis is unavailable
  (configurable).
- **Semantic cache.** Reworded repeat questions (`What is the capital of France?` /
  `capital of france`) are served from Redis without calling the provider.
- **Observability.** Prometheus metrics for requests, latency, tokens/sec, token
  counts, cost per request, cache hits and money saved; OpenTelemetry traces with
  `gen_ai.*` attributes for every request and upstream call.

## Quick start

Needs Docker.

```bash
cp .env.example .env          # optional: add OPENAI_API_KEY / GEMINI_API_KEY
docker compose up -d --build
```

| URL | What |
|-----|------|
| http://localhost:8090 | Gateway |
| http://localhost:9090 | Prometheus |
| http://localhost:16686 | Jaeger UI (service `llm-gateway`) |

Without API keys only the mock provider is enabled, which is enough to try everything:

```bash
curl -s localhost:8090/v1/chat/completions \
  -H 'Authorization: Bearer my-client-key' \
  -d '{"model":"mock-1","messages":[{"role":"user","content":"What is the capital of France?"}]}'
```

With keys set:

```bash
curl -s localhost:8090/v1/chat/completions \
  -d '{"model":"gemini-2.5-flash","messages":[{"role":"system","content":"Be brief."},{"role":"user","content":"Explain token buckets"}],"max_tokens":200}'
```

Any OpenAI SDK works by pointing its base URL at `http://localhost:8090/v1`.

## API

| Method | Path | Description |
|--------|------|-------------|
| POST | `/v1/chat/completions` | OpenAI-compatible chat (`model`, `messages`, `max_tokens`, `temperature`). Streaming is not supported. |
| GET | `/v1/models` | Model prefixes and the provider each routes to |
| GET | `/metrics` | Prometheus metrics |
| GET | `/healthz` | Liveness |

Response headers:

| Header | Meaning |
|--------|---------|
| `X-RateLimit-Limit`, `X-RateLimit-Remaining` | Bucket size and tokens left for this client |
| `Retry-After` | Seconds to wait, on 429 |
| `X-Cache` | `HIT` or `MISS` |
| `X-Cache-Similarity` | Cosine similarity of the cached question, on a hit |

Send `Cache-Control: no-cache` to skip the cache for a request.

Errors use the OpenAI shape: `{"error": {"message": "...", "type": "..."}}` with status
400 (bad request), 404 (unknown model), 429 (rate limited) or the upstream status.

## How it works

### Rate limiting

`internal/ratelimit/token_bucket.lua` stores `tokens` and the last refill time in a Redis
hash per client. Each request runs the script once: refill by elapsed time × rate, take
one token if available, otherwise return how long to wait. Because the whole
read-modify-write happens inside Redis, concurrent requests from many gateway instances
can never overspend a bucket (`TestConcurrentRequestsNeverOverspend` fires 200 parallel
requests at a 50-token bucket and expects exactly 50 to pass). Idle buckets expire on
their own.

### Semantic cache

A cached answer is reused only when:

1. the model, `max_tokens` and every earlier message match exactly, and
2. the last user message is similar enough to a cached one
   (cosine similarity ≥ `CACHE_SIMILARITY_THRESHOLD`, default 0.9), and
3. the request is not sampled (`temperature` unset or 0).

Questions are turned into vectors locally with the hashing trick: lowercase words,
stop words removed, plurals folded, unigrams + bigrams hashed into 1024 dimensions.
This needs no embedding model or API call and catches rewordings that share most of
their words, but not true paraphrases with different vocabulary. The `Embedder`
interface lets a real embedding model replace it. Entries expire after `CACHE_TTL` and
each conversation context keeps at most `CACHE_MAX_ENTRIES`.

### Metrics

| Metric | Type | Labels |
|--------|------|--------|
| `gateway_requests_total` | counter | provider, model, status |
| `gateway_request_duration_seconds` | histogram | provider, model |
| `gateway_tokens_per_second` | histogram | provider, model |
| `gateway_tokens_total` | counter | provider, model, type (prompt/completion) |
| `gateway_cost_usd_total` | counter | provider, model |
| `gateway_cost_per_request_usd` | histogram | provider, model |
| `gateway_cache_requests_total` | counter | model, result (hit/miss) |
| `gateway_cache_saved_usd_total` | counter | model |
| `gateway_rate_limited_total` | counter | |

Cost comes from the per-1M-token price table in `internal/metrics/pricing.go`. Update
it when provider prices change; the mock model has a made-up price so cost graphs have
data locally.

Useful queries:

```promql
histogram_quantile(0.95, sum by (le, model) (rate(gateway_request_duration_seconds_bucket[5m])))
sum by (model) (rate(gateway_cost_usd_total[1h])) * 3600        # USD per hour
sum(rate(gateway_cache_requests_total{result="hit"}[5m])) / sum(rate(gateway_cache_requests_total[5m]))
```

### Tracing

Each request produces a server span, an `llm.chat` span with `gen_ai.request.model`,
`gen_ai.system`, `gen_ai.usage.input_tokens/output_tokens` and `gateway.cost_usd`, a
`cache.lookup` span, and client spans for the HTTP calls to OpenAI or Gemini. Tracing is
on when `OTEL_EXPORTER_OTLP_ENDPOINT` is set.

## Configuration

| Variable | Default | Description |
|----------|---------|-------------|
| `GATEWAY_PORT` | `8080` | Listen port |
| `OPENAI_API_KEY` / `OPENAI_BASE_URL` | – / OpenAI | Enables the OpenAI provider (any compatible API via base URL) |
| `GEMINI_API_KEY` / `GEMINI_BASE_URL` | – / Google | Enables the Gemini provider |
| `MOCK_ENABLED` | `true` | Enables `mock*` models |
| `MOCK_LATENCY` | `50ms` | Simulated model latency |
| `FALLBACK_MODEL` | – | Model to retry on after a 429/5xx |
| `REDIS_ADDR` | – | Enables rate limiting and caching |
| `RATE_LIMIT_CAPACITY` | `60` | Bucket size (burst) per client |
| `RATE_LIMIT_REFILL_PER_SEC` | `1` | Tokens added per second |
| `RATE_LIMIT_FAIL_OPEN` | `true` | Allow traffic when Redis is down |
| `CACHE_ENABLED` | `true` | Semantic cache on/off |
| `CACHE_SIMILARITY_THRESHOLD` | `0.9` | Minimum cosine similarity for a hit |
| `CACHE_TTL` | `1h` | Cache entry lifetime |
| `CACHE_MAX_ENTRIES` | `500` | Entries kept per conversation context |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | – | OTLP/HTTP endpoint, enables tracing |

## Load test

`cmd/loadtest` runs concurrent workers against the gateway and reports throughput and
latency percentiles. Requests are spread over 1,000 API keys so each client stays under
its own rate limit, and sent with `Cache-Control: no-cache` so every one goes through
the provider path.

```bash
go run ./cmd/loadtest -url http://localhost:8090 -c 200 -d 15s
```

Result on a laptop (AMD Ryzen 5 7530U, 12 threads), one gateway container from
`docker compose`, with rate limiting, metrics and tracing on, and the mock provider
adding 50 ms of simulated model latency:

```
duration      15.002s
concurrency   200
requests      57597
throughput    3839 req/s (3839 successful req/s)
status codes  200=57597
latency (200) p50=51.6ms p95=53.8ms p99=55.5ms max=116.5ms
```

Gateway overhead on top of the 50 ms model time is about 1.6 ms at p50 and 5.5 ms at
p99; throughput here is bounded by concurrency × model latency, not by the gateway.

## Development

```bash
go test ./...                 # unit tests (Redis is faked with miniredis)
go run ./cmd/gateway          # mock provider only, no Redis
REDIS_ADDR=localhost:6379 go run ./cmd/gateway
```

```
cmd/gateway        entry point, wiring
cmd/loadtest       load generator
internal/config    environment configuration
internal/provider  OpenAI, Gemini and mock adapters, shared types
internal/router    model → provider routing, fallback
internal/ratelimit Redis token bucket (Lua) and HTTP middleware
internal/cache     semantic cache and hashing embedder
internal/metrics   Prometheus metrics and pricing table
internal/tracing   OpenTelemetry setup
internal/server    HTTP handlers
deploy/            Prometheus config
```
