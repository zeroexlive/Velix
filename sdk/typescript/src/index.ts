/**
 * Velix TypeScript SDK (in-repo). Sandbox/testnet only: markets, deposits,
 * withdrawals and strategies are disabled by default and trade_ready is
 * false. API keys carry read/trade scopes only — never withdrawal, key
 * management or security actions. Reference prices are external_reference
 * and never execute; advanced-order triggers use the local last trade.
 */

export interface PlaceOrderRequest {
  symbol: string;
  side: "buy" | "sell";
  type: "limit" | "market";
  time_in_force?: "GTC" | "IOC" | "FOK" | "POST_ONLY";
  price?: string;
  quantity?: string;
  quote_budget?: string;
  client_order_id: string;
  trigger_price?: string;
  trailing_bps?: number;
  oco_group?: string;
  display_quantity?: string;
  expires_at?: string;
}

export class VelixAPIError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public requestId: string,
  ) {
    super(`velix: ${status} ${code}: ${message} (request ${requestId})`);
  }
}

export class VelixClient {
  constructor(
    private baseUrl: string,
    private apiKey = "",
  ) {
    this.baseUrl = baseUrl.replace(/\/$/, "");
  }

  private async request<T>(method: string, path: string, body?: unknown): Promise<T> {
    const headers: Record<string, string> = {};
    if (body !== undefined) headers["Content-Type"] = "application/json";
    if (this.apiKey) headers["X-Velix-Api-Key"] = this.apiKey;
    const resp = await fetch(this.baseUrl + path, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    const data = (await resp.json().catch(() => ({}))) as Record<string, unknown>;
    if (!resp.ok) {
      throw new VelixAPIError(
        resp.status,
        String(data.code ?? "http_error"),
        String(data.message ?? resp.statusText),
        String(data.request_id ?? ""),
      );
    }
    return data as T;
  }

  status(): Promise<Record<string, unknown>> {
    return this.request("GET", "/api/v1/public/status");
  }
  markets(): Promise<Record<string, unknown>> {
    return this.request("GET", "/api/v1/public/markets");
  }
  ticker(symbol: string): Promise<Record<string, unknown>> {
    return this.request("GET", `/api/v1/public/markets/${symbol}/ticker`);
  }
  depth(symbol: string): Promise<Record<string, unknown>> {
    return this.request("GET", `/api/v1/public/markets/${symbol}/depth`);
  }
  trades(symbol: string): Promise<Record<string, unknown>> {
    return this.request("GET", `/api/v1/public/markets/${symbol}/trades`);
  }
  placeOrder(order: PlaceOrderRequest): Promise<Record<string, unknown>> {
    return this.request("POST", "/api/v1/orders", order);
  }
  orders(symbol: string): Promise<Record<string, unknown>> {
    return this.request("GET", `/api/v1/orders?symbol=${symbol}`);
  }
  cancelOrder(symbol: string, orderId: string): Promise<Record<string, unknown>> {
    return this.request("POST", `/api/v1/orders/${orderId}/cancel`, { symbol });
  }
  copyLeaders(): Promise<Record<string, unknown>> {
    return this.request("GET", "/api/v1/public/copy/leaders");
  }
  referralDashboard(): Promise<Record<string, unknown>> {
    return this.request("GET", "/api/v1/referral/dashboard");
  }
  verifyReferral(uid: string): Promise<Record<string, unknown>> {
    return this.request("GET", `/api/v1/referral/verify?uid=${encodeURIComponent(uid)}`);
  }
  // Staff admin surface (staff session + CSRF + step-up, not API key).
  listAdjustments(status = ""): Promise<Record<string, unknown>> {
    return this.request("GET", `/staff/v1/admin/finance/adjustments${status ? `?status=${status}` : ""}`);
  }
  listGateEvidence(gateId = "", status = ""): Promise<Record<string, unknown>> {
    return this.request("GET", `/staff/v1/admin/launch-gates/evidence?gate_id=${gateId}&status=${status}`);
  }
  retryWebhookEvent(eventId: string): Promise<Record<string, unknown>> {
    return this.request("POST", `/staff/v1/admin/webhooks/${encodeURIComponent(eventId)}/retry`, {});
  }
  releaseQuarantine(provider: string, eventId: string, bodyHash: string, reason: string): Promise<Record<string, unknown>> {
    return this.request("POST", "/staff/v1/admin/webhooks/quarantine/release",
      { provider, event_id: eventId, body_hash: bodyHash, reason });
  }
}
