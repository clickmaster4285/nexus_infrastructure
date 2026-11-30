import axios from "axios";

/**
 * Shared Axios client for the Nexus Go API.
 * - credentials: include session cookie (nexus_session)
 * - baseURL: NEXT_PUBLIC_API_URL (default http://localhost:5000)
 */
export const api = axios.create({
  baseURL: process.env.NEXT_PUBLIC_API_URL,
  withCredentials: true,
  headers: {
    "Content-Type": "application/json",
  },
});

export type ApiErrorBody = string;

export function getApiErrorMessage(err: unknown, fallback = "Something went wrong"): string {
  if (!axios.isAxiosError(err)) {
    return err instanceof Error ? err.message : fallback;
  }
  const data = err.response?.data;
  if (typeof data === "string" && data.trim()) return data.trim();
  if (data && typeof data === "object" && "message" in data && typeof (data as { message: unknown }).message === "string") {
    return (data as { message: string }).message;
  }
  return err.message || fallback;
}
