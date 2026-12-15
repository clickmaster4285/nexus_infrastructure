import { createClient } from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import { MetricsService } from "@/gen/nexus/metrics/v1/metrics_pb";

const baseUrl = process.env.NEXT_PUBLIC_API_URL ?? "";

/** Connect client for MetricsService (WatchMetrics). Cookie session via credentials. */
export const metricsClient = createClient(
  MetricsService,
  createConnectTransport({
    baseUrl,
    fetch: (input, init) => fetch(input, { ...init, credentials: "include" }),
  }),
);
