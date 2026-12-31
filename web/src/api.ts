import {createContext, useContext, useMemo} from "react";
export type Role = "manager" | "owner" | "worker" | "inspector";
export type User = { id: string; email: string; name: string; role: Role; roles?: Role[] };
export type Property = { id: string; name: string; accessInstructions: string };
type LinkedTurnoverJob = { id: string; title: string };
export type Job = {
  kind?: "task" | "workflow";
  automatic?: boolean;
  unassigned?: boolean;
  id: string;
  title: string;
  propertyId: string;
  propertyName: string;
  accessInstructions: string;
  workerName: string;
  schedule?: JobSchedule;
  workState?: WorkState;
  pickList?: SupplyItem[];
  openClaims?: number;
  sourceClaimId?: string;
  sourceClaimJobId?: string;
  checklist?: ChecklistVersion & PropertyChecklistSettingsForJob;
  checkoutAccessMethod?: "concierge" | "lockbox";
  checkinMode?: "staffed" | "self";
  entryGate?: EntryGate;
  linkedCleaningJobs?: LinkedTurnoverJob[];
  linkedCheckinJobs?: LinkedTurnoverJob[];
};

export type JobSchedule = {
  accessStart: string;
  accessEnd: string;
} & ({ scheduledAt: string; dueAt?: never; guestArrivalAt?: never } | {
  dueAt: string; scheduledAt?: never; guestArrivalAt: string; leadMinutes: number;
});
export type EvidenceKind = "photo" | "video";
export type ChecklistStep = { position?: string; title: string; instructions: string; requiredEvidence?: EvidenceKind[]; preEntry?: boolean };
export type WorkState = "in_progress" | "blocked" | "flagged" | "completed" | "exception";
export type WorkAction = "step" | "block" | "flag" | "resume" | "rework" | "exception" | "exception_release";
export type EntryGate = {
  state: "blocked" | "released";
  requirement: "checkout" | "cleaning";
  releasedBy?: "verification" | "exception";
  prerequisiteJobId?: string;
};
export type VisitEvent = "arrival" | "departure";
export type JobVisit = Partial<Record<VisitEvent, string>>;
export type SupplyItem = { name: string; quantity: number; storageLocation?: string };
export type FulfillmentPolicy = {
  mode: "storage_only" | "capped_purchase"; storage?: string; eligibleItems?: string[]; cap?: string; currency?: string;
};
export type WorkerClaim = {
  id: string; kind: "supplies" | "service" | "repair"; items: SupplyItem[]; note: string; worker: string; createdAt: string;
  resolution?: "resolved" | "follow_up" | "spending_request"; resolutionNote?: string; resolvedBy?: string; resolvedAt?: string;
  followUpJobId?: string; spendingRequestId?: string;
  tracked?: boolean; linked?: boolean; assignedHere?: boolean; inventoryLinked?: boolean; deliveryAllowed?: boolean; storageShort?: boolean; blocksReadiness?: boolean;
  picked?: number[]; delivered?: number[]; purchased?: number[]; problemPhotoId?: string;
  spendingStatus?: "pending" | "approved" | "declined";
  purchase?: { eligible: boolean[]; currency: string; limit: string; status: "pending" | "declined" | "authorized" | "unavailable" };
  reimbursement?: { amount: string; currency: string; receiptId: string; submittedAt: string; reviewedAt?: string; paidAt?: string };
};
export type ReceiptValues = {
  amount: string; currency: string; receivedDate: string; reference: string;
};
export type IncomeReceipt = ReceiptValues & {
  id: string; propertyId: string; propertyName: string; version: number;
  history: (ReceiptValues & { version: number; actorId: string; actor: string; reason?: string; recordedAt: string })[];
};
export type PropertyActivityEntry =
  | (ReceiptValues & { kind: "income_received"; id: string; version: number })
  | { kind: "service_completed"; id: string; title: string; serviceType: string; completedAt: string };

export type Notification = {
  id: string; kind: "income_received" | "service_completed" | "chat_message"; propertyId: string;
  propertyName: string; recordId: string; conversationId?: string; title: string; createdAt: string; readAt?: string;
};
export type NotificationPreferences = {
  incomeEnabled: boolean; serviceMode: "none" | "all" | "selected";
  serviceTypes: string[]; availableServiceTypes: string[];
};
export type ApprovalRule = { id: string; propertyId: string; currency: string; category?: string; limit: string };
export type SpendingRequest = {
  id: string; propertyId: string; propertyName: string; jobId?: string; jobTitle?: string;
  sourceClaimId?: string; workerPurchase?: boolean; category: string; amount: string; currency: string; reason: string; quote?: string;
  status: "pending" | "approved" | "declined";
  approvalEvaluation?: { ruleId: string; category?: string; limit: string; outcome: "automatic" | "manual" };
  history: { kind: "submitted" | "approved" | "declined" | "automatically_approved"; actorId: string; actor: string; note?: string; at: string }[];
};
export type JobWork = {
  reference?: { isSource: boolean; positions: string[]; examples: { mediaId: string; kind: EvidenceKind; step: number }[] };
  attempt: number; state: WorkState; completedSteps: number; completedAt?: string;
  checkinOutcome?: "staffed_handoff" | "ready_for_self_checkin";
  evidence: { mediaId: string; operationId: string; attempt: number; step: number; kind: EvidenceKind }[];
  history: { reportId?: string; attempt: number; kind: WorkAction; actor: string; note: string; at: string }[];
  supplies: { mode: FulfillmentPolicy["mode"]; pickup?: { picked: number[]; delivered?: number[]; confirmedAt: string }; claims: WorkerClaim[] };
  visit: JobVisit;
  entryGate?: EntryGate;
};
export type ChecklistVersion = {
  id: string; templateId: string; title: string; serviceType: string; version: number; steps: ChecklistStep[];
};
export type PropertyChecklistSettings = { accessInstructions?: string; instructions: string; problemSpots: string[]; evidenceSteps?: ChecklistStep[]; supplies?: SupplyItem[]; fulfillment?: FulfillmentPolicy };
type PropertyChecklistSettingsForJob = { propertyInstructions: string; problemSpots: string[] };
export type PropertyWorker = { id: string; name: string };

export function operationFor(previous: { payload: string; id: string } | undefined, data: object) {
  const payload = JSON.stringify(data);
  return previous?.payload === payload ? previous : { payload, id: crypto.randomUUID() };
}

export class APIError extends Error {
  constructor(message: string, readonly status: number, readonly code?: string, readonly params?: Record<string, string | number>) {
    super(message);
  }
}

export type Profile = {id: string; role: Role; properties: string[]; jobs: string[]; spending: string[]; income:string[]; conversations: string[]};
export type Access = { loginId: string; profiles: Profile[]; sections: string[]; favorites: string[] };
export const Actor = createContext<string | undefined>(undefined);

// Capture the actor when rendering. Async uploads and retries keep their origin
// even if another screen is mounted before they finish.
export function useApi() {
  const actor = useContext(Actor);
  return useMemo(() => {
    function bound<T>(path: string, options: Parameters<typeof api>[1] = {}) {
      return api<T>(path, { ...options, headers: {
        ...(actor ? { "X-Reve-Profile": actor, "X-Reve-Context": actor } : {}),
        ...options.headers,
      } });
    }
    bound.media = (url: string) => actor ? url + (url.includes("?") ? "&" : "?") + "workspaceProfile=" + encodeURIComponent(actor) : url;
    return bound;
  }, [actor]);
}

let workspaceProfile: string | undefined;

export function setWorkspaceProfile(user: User | null) {
  workspaceProfile = user?.id;
}

export async function api<T>(
  path: string,
  { method = "GET", body, signal, headers }: { method?: string; body?: unknown; signal?: AbortSignal; headers?: Record<string, string> } = {},
): Promise<T> {
  let response: Response;
  try {
    response = await fetch("/api/v1" + path, {
      method,
      headers: {
        ...(body === undefined ? {} : { "Content-Type": body instanceof Blob ? body.type || "application/octet-stream" : "application/json" }),
        ...(workspaceProfile && !path.startsWith("/direct/") ? { "X-Reve-Profile": workspaceProfile } : {}),
        ...headers,
      },
      body: body instanceof Blob ? body : body === undefined ? undefined : JSON.stringify(body),
      signal,
    });
  } catch (error) {
    if (signal?.aborted) throw error;
    throw new Error("Could not reach Reve. Check your connection and try again.");
  }
  if (!response.ok) {
    const result = await response.json().catch(() => null);
    const messages: Record<string, string> = {
      invalid_credentials: "Incorrect email or password.",
      not_found: "Record not found.",
      workspace_changed: "Reload your current workspace.",
      listing_changed: "The listing changed. Compare the latest revision before continuing.",
    };
    const message = Object.hasOwn(messages, result?.code) ? messages[result.code] : result?.error;
    throw new APIError(message ?? "Could not load this page. Try again.", response.status, result?.code, result?.params);
  }
  if (response.status === 204) return undefined as T;
  return response.json();
}

export function notice(error: unknown) {
  return error instanceof Error ? error.message : "Something went wrong. Try again.";
}
