import type { Encoding } from "./bytes";
export interface BlobData {
  encoding: Encoding;
  data: string;
}
export interface RecordData {
  key: BlobData;
  value: BlobData;
  key_bytes: number;
  value_bytes: number;
  preview: boolean;
}
export interface Statistics {
  live_keys: number;
  live_bytes: number;
  log_bytes: number;
}
export interface KeyPage {
  records: RecordData[];
  next_after: string;
}
export interface LogRecord {
  offset: number;
  size: number;
  version: number;
  operation: "SET" | "DELETE";
  state: "current" | "superseded" | "tombstone";
  key_bytes: number;
  value_bytes: number;
  key_preview: string | null;
  value_preview: string | null;
}
export interface LogPage {
  records: LogRecord[];
  next_offset: number;
  log_bytes: number;
}
export interface Compaction {
  before: Statistics;
  after: Statistics;
  reclaimed_bytes: number;
  verified: boolean;
  sha256: string;
  duration_ms: number;
}
export interface Recovery {
  kind: string;
  isolated: boolean;
  verified: boolean;
  steps: string[];
  committed_log_bytes: number;
  damaged_log_bytes: number;
  repaired_log_bytes: number;
  limitations: string;
}
export class ApiError extends Error {
  code: string;
  status: number;
  constructor(message: string, code: string, status: number) {
    super(message);
    this.code = code;
    this.status = status;
  }
}
export async function api<T>(
  operation: string,
  body?: object,
  signal?: AbortSignal,
): Promise<T> {
  let response: Response;
  try {
    response = await fetch(`/api/${operation}`, {
      method: body === undefined ? "GET" : "POST",
      headers:
        body === undefined ? undefined : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal,
    });
  } catch (error) {
    if (signal?.aborted) throw error;
    window.dispatchEvent(
      new CustomEvent("studio:connection", { detail: "offline" }),
    );
    throw new ApiError(
      "Cannot reach Studio. Check that the Go server is running.",
      "connection",
      0,
    );
  }
  window.dispatchEvent(
    new CustomEvent("studio:connection", {
      detail: response.status >= 500 ? "unavailable" : "connected",
    }),
  );
  let result: { data: T; error?: { code: string; message: string } };
  try {
    result = await response.json();
  } catch {
    throw new ApiError(
      "The server returned an invalid response. Check the server log.",
      "response",
      response.status,
    );
  }
  if (!response.ok)
    throw new ApiError(
      result.error?.message ?? "Request failed.",
      result.error?.code ?? "request",
      response.status,
    );
  return result.data;
}
export function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : "Operation failed.";
}
export function size(n: number): string {
  if (n < 1024) return `${n.toLocaleString()} B`;
  if (n < 1048576) return `${(n / 1024).toFixed(1)} KiB`;
  return `${(n / 1048576).toFixed(2)} MiB`;
}
