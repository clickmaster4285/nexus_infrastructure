import { api } from "@/lib/api";
import type { AppTimings } from "@/config/timings";

/** Timings from the core (root .env). Cookie session required. */
export async function getConfigTimings(): Promise<AppTimings> {
  const { data } = await api.get<AppTimings>("/api/config/timings");
  return data;
}
