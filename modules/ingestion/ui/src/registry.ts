import {
  type ConnectorService,
  ConnectorServiceStatus,
} from "@knowcel/ingestion-api/knowcel/ingestion/v1/ingestion_pb";
import { Code, ConnectError } from "@knowcel/module-sdk";
import { fieldViolations, type Tone } from "@knowcel/ui";

/** A service that has not been heard from for this long is offline (heartbeats come every 30 s). */
export const OFFLINE_AFTER_SECONDS = 180;

export type ServiceState = "online" | "pending" | "offline" | "rejected";

/** Where a service is, as the page shows it: its approval first, then whether it answers. */
export function serviceState(s: ConnectorService, now = Date.now()): ServiceState {
  if (s.status === ConnectorServiceStatus.PENDING) return "pending";
  if (s.status === ConnectorServiceStatus.REJECTED) return "rejected";
  const seen = s.lastSeenTime ? Number(s.lastSeenTime.seconds) : 0;
  return seen > 0 && now / 1000 - seen <= OFFLINE_AFTER_SECONDS ? "online" : "offline";
}

export const serviceStateText: Record<ServiceState, { label: string; tone: Tone }> = {
  online: { label: "Online", tone: "success" },
  pending: { label: "Pending approval", tone: "warning" },
  offline: { label: "Offline", tone: "danger" },
  rejected: { label: "Rejected", tone: "neutral" },
};

/** What a failed registry request means for the user, in the words the page shows. */
export function registryError(err: unknown): Error | null {
  if (!err) return null;
  const error = ConnectError.from(err);
  if (error.code === Code.Unavailable) {
    return new Error("Connectors are not available right now. Try again in a moment.");
  }
  if (error.code === Code.PermissionDenied) {
    return new Error("Only platform admins can manage connectors.");
  }
  if (error.code === Code.NotFound) {
    return new Error("It no longer exists. Reload the list.");
  }
  if (error.code === Code.AlreadyExists) {
    return new Error("A connector with this name already exists. Choose another name.");
  }
  return new Error(error.rawMessage);
}

/** Like `registryError`, but keeps the field violations of a rejected form for `ErrorMessage` to list. */
export function formError(err: unknown): unknown {
  return fieldViolations(err).length > 0 ? err : registryError(err);
}
