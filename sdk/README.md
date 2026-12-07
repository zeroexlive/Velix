# Velix SDKs (Phase 8)

In-repo Go (`sdk/go/velix`) and TypeScript (`sdk/typescript`) clients for
the Velix **sandbox** API. Markets, deposits, withdrawals and strategies
are disabled by default; `trade_ready` is false; there is no real-funds,
mainnet or public-launch path.

- API keys carry `read`/`trade` scopes only — never withdrawal, key
  management or security actions. Strategy allocations are session-only.
- Prices/quantities are exact decimal strings; advanced orders
  (stop/OCO/trailing/iceberg/expiry) trigger on the **local last trade
  only**. Ourbit reference data is labelled `external_reference` and
  never executes.
- Errors use the Velix envelope `{code,message,request_id,details}`.

## Go example

```go
client := velix.New("http://localhost:8080", os.Getenv("VELIX_API_KEY"))
status, err := client.Status(ctx)          // honest disabled components
order, err := client.PlaceOrder(ctx, velix.PlaceOrderRequest{
    Symbol: "ETHUSDT", Side: "sell", Type: "limit", TimeInForce: "GTC",
    Price: "2850", Quantity: "0.5", ClientOrderID: "stop-1",
    TriggerPrice: "2900", // pending_trigger until a local trade crosses
})
```

## TypeScript example

```ts
import { VelixClient } from "@velix/sdk";
const client = new VelixClient("http://localhost:8080", process.env.VELIX_API_KEY);
const status = await client.status();
const leaders = await client.copyLeaders(); // actual fills only, performance unavailable
```

Contract tests: `go test ./sdk/...` (local httptest server);
`cd sdk/typescript && npx tsc --noEmit` for typechecking.
